import AppKit
import Foundation
import Observation
import os
import ArgusKit

/// The ArgusKit task model. Aliased because SwiftUI code lives alongside Swift
/// Concurrency's `Task`, and the two names collide; using `ArgusTask` for the
/// model keeps `Task { … }` (concurrency) unambiguous when qualified.
typealias ArgusTask = ArgusKit.Task

/// The app's single source of truth: owns the ``ArgusClient``, the task list,
/// the current selection, and the connection state. `@MainActor` because every
/// property drives SwiftUI; `@Observable` so views re-render on mutation.
@MainActor
@Observable
final class AppState {
    /// Coarse connection status surfaced in the toolbar + banner.
    enum ConnectionState: Equatable {
        case connecting
        case connected
        case error(String)
    }

    // MARK: - Observable state

    private(set) var tasks: [ArgusTask] = []
    var selectedTaskID: ArgusTask.ID?
    private(set) var connection: ConnectionState = .connecting

    /// Task ids the daemon currently reports as blocked waiting on the user.
    /// Fed incrementally from `session.needs_input` events and rebuilt wholesale
    /// on every `/api/tasks` snapshot. Drives the dock badge, the menu-bar count,
    /// and the sidebar needs-input marker.
    private(set) var needsInputTaskIDs: Set<String> = []

    /// Task ids currently bound to a live Hera role (worker or coordinator),
    /// mirroring the TUI's "hera-managed" classification (`hideHeraManaged` /
    /// `isHeraSpawnedWorker` in `internal/tui/taskview/tasklist.go`): a task
    /// with a live binding in the `/api/hera` roster. There is no such field
    /// on ``ArgusKit/Task`` itself — `GET /api/hera` is a separate endpoint —
    /// so this is rebuilt wholesale alongside every task snapshot
    /// (``refreshHeraManagedTaskIDs()``), the same cadence ``HeraTab`` already
    /// polls on its own. Drives the sidebar's hera-managed visibility toggle.
    private(set) var heraManagedTaskIDs: Set<String> = []

    /// Bound to the New Task sheet's presentation so both the toolbar `+` and the
    /// menu-bar "New Task…" item can open it. Owned here (not in a view's local
    /// `@State`) so an out-of-window trigger still works.
    var isPresentingNewTask = false

    /// Prompt text handed to the next New Task sheet (from the palette's "New task: …" row).
    var newTaskDraft = ""

    /// Bound to the shortcuts-help sheet's presentation (Cmd+Shift+/).
    var isPresentingShortcutsHelp = false

    /// Opens a scene by id; installed by the main window, which owns `openWindow`.
    @ObservationIgnored var openWindowHandler: (@MainActor (String) -> Void)?

    // MARK: - Workspace (sidebar grouping, filter, palette, split)

    var workspaceFilter: WorkspaceFilter {
        didSet { preferences.showHeraManaged = workspaceFilter.showHeraManaged }
    }

    var workspaceFolds: WorkspaceFolds {
        didSet {
            preferences.collapsedSections = Array(workspaceFolds.collapsedSections)
            preferences.openFolds = Array(workspaceFolds.openFolds)
        }
    }

    var workspaceSections: [WorkspaceSection] {
        WorkspaceBuilder.build(tasks: tasks, filter: workspaceFilter, heraManaged: heraManagedTaskIDs)
    }

    var visibleTaskOrder: [String] {
        WorkspaceBuilder.visibleOrder(workspaceSections, folds: workspaceFolds,
                                      forceOpen: workspaceFilter.isNarrowing)
    }

    var attentionCounts: [TaskAttention: Int] { WorkspaceBuilder.counts(tasks) }

    enum Palette: Equatable { case jump, commands }
    var palette: Palette?

    /// Terminal on the left, `splitTab` on the right.
    var isSplit: Bool {
        didSet { preferences.splitDetail = isSplit }
    }
    var splitTab: DetailTab = .diff

    /// Bumped to move keyboard focus into the sidebar filter field.
    private(set) var filterFocusRequest = 0

    var terminalFontSize: Double {
        didSet {
            preferences.terminalFontSize = terminalFontSize
            for controller in terminalControllers.values { controller.setFontSize(terminalFontSize) }
        }
    }

    private(set) var usage: ProviderUsage?
    private var usagePollTask: _Concurrency.Task<Void, Never>?

    // MARK: - Settings mirrors (observable; persisted via Preferences)

    /// Whether to post a notification when a task needs input.
    var notifyOnNeedsInput: Bool {
        didSet { preferences.notifyOnNeedsInput = notifyOnNeedsInput }
    }
    /// Whether to post a notification when a task goes idle (app not frontmost).
    var notifyOnIdle: Bool {
        didSet { preferences.notifyOnIdle = notifyOnIdle }
    }
    /// Whether the menu-bar extra is shown.
    var showMenuBarExtra: Bool {
        didSet { preferences.showMenuBarExtra = showMenuBarExtra }
    }

    /// Project + backend names pulled from `/api/config`, feeding the New
    /// Task sheet's pickers.
    private(set) var projectNames: [String] = []
    private(set) var backendNames: [String] = []
    /// The daemon's configured default backend name (`Defaults.Backend`), used
    /// to label the New Task sheet's "use default" backend option.
    private(set) var defaultBackendName: String = ""
    private(set) var configFileError = ""
    private var configRefreshID: UUID?
    /// Accounts from `GET /api/accounts`; the New Task sheet shows its picker
    /// only when more than one supports the selected backend.
    private(set) var accounts: [Account] = []
    /// Backend name → `BackendInfo` (with its family metadata) from
    /// `GET /api/backends`; empty against a daemon that predates it.
    private(set) var backendInfos: [String: BackendInfo] = [:]

    /// Backend name → family kind, for ``NewTaskAccount``.
    var backendKinds: [String: String] {
        backendInfos.compactMapValues(\.kind)
    }

    /// Which tab of the selected task's detail view is showing. Forced to
    /// ``DetailTab/terminal`` after creating or forking a task so the user
    /// lands on the live session rather than whatever tab a previously
    /// selected task left scrolled to.
    enum DetailTab: Hashable, CaseIterable {
        case terminal, diff, files, info, messages

        /// Parses `ARGUS_MAC_INITIAL_TAB`'s value; unrecognized strings are ignored.
        init?(envValue: String) {
            switch envValue {
            case "terminal": self = .terminal
            case "diff": self = .diff
            case "files": self = .files
            case "info": self = .info
            case "messages": self = .messages
            default: return nil
            }
        }
    }
    var activeDetailTab: DetailTab = .terminal

    /// Which content the sidebar itself shows (`add-mac-hera-rail-toggle`) —
    /// the flat task list, or the nested Hera tree alongside its dual-pane
    /// detail view. The only way into Hera mode; the old toolbar roster
    /// toggle was retired in Stage 6.
    enum SidebarMode: Hashable {
        case tasks, hera
    }
    var sidebarMode: SidebarMode = .tasks

    /// The role currently selected in the Hera-tree sidebar mode. Separate
    /// from ``selectedTaskID`` so switching ``sidebarMode`` never disturbs
    /// either selection — each mode keeps its own. Set by the tree view's row
    /// taps; Stage 5's dual-pane view reacts to this (and
    /// ``activeHeraOrchestrator``) instead of ``selectedTaskID``.
    var selectedHeraRoleID: Int64?

    /// Local (unpersisted) expand/collapse state for the Hera-tree sidebar's
    /// nodes — never synced to the daemon or across clients. Survives a
    /// roster refresh because ``HeraTreeNode/id`` is stable across polls.
    var heraFoldState = HeraFoldState()

    /// Whether the Teams sidebar lists archived teams and roles. Off by default.
    var showHiddenHera = false

    /// Non-nil while the Teams rename sheet is open.
    var renamingHera: HeraRenameTarget?

    /// The role selected in the Teams sidebar, resolved against the cached roster.
    var selectedHeraRole: HeraRole? {
        guard let currentHeraRoster, let selectedHeraRoleID else { return nil }
        return (currentHeraRoster.orchestrators.flatMap(\.roles) + currentHeraRoster.freelance)
            .first { $0.roleID == selectedHeraRoleID }
    }

    /// The most recently fetched `GET /api/hera` roster, cached for the
    /// Hera-tree sidebar and Stage 5's dual-pane view (``activeHeraOrchestrator``).
    /// Populated by ``refreshHeraRoster()``, which the tree sidebar's own poll
    /// loop drives.
    private(set) var currentHeraRoster: HeraRoster?

    /// The orchestrator containing the currently selected Hera role — i.e.
    /// the orchestrator whose coordinator task Stage 5's dual-pane view pins
    /// to its left pane. `nil` when nothing is selected or the roster hasn't
    /// loaded yet.
    var activeHeraOrchestrator: HeraOrchestrator? {
        guard let currentHeraRoster, let selectedHeraRoleID else { return nil }
        let allRoles = currentHeraRoster.orchestrators.flatMap(\.roles) + currentHeraRoster.freelance
        guard let role = allRoles.first(where: { $0.roleID == selectedHeraRoleID }) else { return nil }
        return currentHeraRoster.orchestrators.first { $0.id == role.orchID }
    }

    /// A destructive/interrupting task action awaiting user confirmation.
    /// Driven by a single `.confirmationDialog` mounted once in
    /// ``ContentView`` — the sidebar context menu and the detail pane's
    /// overflow menu both just set this instead of owning their own dialogs.
    enum PendingConfirmation {
        case stop(ArgusTask)
        case delete(ArgusTask)
        /// The toolbar overflow menu's "Prune stale worktrees" item — global
        /// and cross-task (not scoped to one ``ArgusTask``), so it carries no
        /// associated value, mirroring the TUI's own Ctrl+R caution gate.
        case pruneCompleted
        case stopAll
        case discard(ArgusTask, path: String)
        case nukeOrchestrator(HeraOrchestrator, HeraNukeCounts)
        case nukeRole(HeraRole)
        case archiveOrchestrator(HeraOrchestrator)
        case hideRole(HeraRole)
        case dismissBoardItem(roleID: Int64, HeraBoardItem)
        case cleanSafeCandidates(count: Int)
        case deleteProject(String)
        case deleteBackend(String)
        case deleteAccount(String)

        /// Raised from the Settings window, so that window hosts the dialog.
        var isSettingsAdmin: Bool {
            switch self {
            case .deleteProject, .deleteBackend, .deleteAccount: return true
            default: return false
            }
        }
    }
    var pendingConfirmation: PendingConfirmation?

    // MARK: - Settings editors (projects, backends, accounts)

    /// A failed Settings delete, shown inline in the pane that raised it.
    var settingsAdminError: String?
    /// Bumped after every Settings write so the panes reload their lists.
    private(set) var settingsAdminRevision = 0

    // MARK: - Hera boards (Decide)

    /// Fleet-wide board counts from `GET /api/hera/board/decision-counts`.
    private(set) var decisionCounts: HeraDecisionCounts?
    /// Per-coordinator board state, kept across navigation so drafts survive.
    private(set) var boardSessions: [Int64: HeraBoardSession] = [:]
    private(set) var boardErrors: [Int64: String] = [:]
    /// Board item ids with an answers request in flight.
    private(set) var boardSubmitting: Set<Int64> = []
    var isPresentingDecide = false

    // MARK: - Merge-safety cleanup

    var isPresentingCleanup = false
    private(set) var cleanupList: CleanupCandidateList?
    private(set) var cleanupError: String?
    private(set) var cleanupOutcome: CleanupOutcome?
    private(set) var isCleaning = false
    private var cleanupPollTask: _Concurrency.Task<Void, Never>?
    var decideRoleID: Int64?
    /// Bumped by Next Decision so the board opens its first open decision.
    private(set) var decisionFocusRequest = 0
    private var watchedBoards: [Int64: Int] = [:]
    private var heraPulseTask: _Concurrency.Task<Void, Never>?
    private(set) var lastDecisionCountsError: String?

    /// Open decisions waiting on the human across every visible team.
    var pendingDecisionCount: Int { decisionCounts?.decisions ?? 0 }

    /// Non-nil while the rename sheet is open, carrying the task being
    /// renamed. Driven by a single `.sheet(item:)` in ``ContentView``.
    var renamingTask: ArgusTask?

    /// Non-nil while the Claude session picker sheet is open, carrying the
    /// task, its available sessions (newest first), and the currently-active
    /// session id (may be `""`). Populated up front by
    /// ``openClaudeSessionPicker(for:)`` — never opened empty/broken on a
    /// fetch failure — and driven by a single `.sheet(item:)` in
    /// ``ContentView``, mirroring ``renamingTask``'s presentation mechanics.
    struct ClaudeSessionPickerState: Identifiable, Equatable {
        let task: ArgusTask
        let sessions: [ClaudeSession]
        let currentSessionID: String
        var id: String { task.id }
    }
    var claudeSessionPicker: ClaudeSessionPickerState?

    /// A transient, non-blocking error surfaced after a failed task action
    /// (stop/restart/resume/archive/rename/fork/delete). Auto-dismisses after
    /// a few seconds; visually mirrors ``ConnectionBanner`` but is
    /// action-scoped rather than connection-scoped (see ``ActionErrorBanner``).
    private(set) var actionError: String?
    private var actionErrorDismissTask: _Concurrency.Task<Void, Never>?

    // MARK: - Collaborators

    let preferences: Preferences
    private var client: ArgusClient?

    /// The pure task-list sync state machine (cursor + reconnect/backoff policy).
    /// Recreated on every ``connect()`` so a rebuilt client starts from a fresh
    /// cursor.
    private var eventSession = EventsStreamSession()
    private var eventStreamTask: _Concurrency.Task<Void, Never>?
    private var snapshotTask: _Concurrency.Task<Void, Never>?
    private var fallbackPollTask: _Concurrency.Task<Void, Never>?

    /// Subscribe-before-snapshot fencing state. While `eventBuffering` is true the
    /// stream is open but the `/api/tasks` snapshot has not landed yet, so decoded
    /// events are buffered and applied on top once it does (see ``consumeEvents(since:)``).
    private var eventBuffering = false
    private var eventBuffer: [DaemonEvent] = []
    private var eventBufferNeedsResnapshot = false

    let notificationManager = NotificationManager()

    /// Burst policy for needs-input notifications (see ``NotificationFloodGate``);
    /// owned here rather than in ``NotificationManager`` so it can be driven
    /// purely by ids/names, matching that pure ArgusKit type's signature.
    private var needsInputFloodGate = NotificationFloodGate()

    /// Slow safety-net poll interval. The 2s poll is gone — the event stream is
    /// the live path; this only heals a silently-wedged stream or a delta the
    /// buffering window happened to miss.
    private let fallbackPollInterval: Duration = .seconds(30)

    private static let log = Logger(subsystem: "com.argus.mac", category: "appstate")

    // MARK: - Launch-state defaults (automation / deep-link hooks)

    /// Set once, before the first task snapshot lands, so the window never
    /// opens empty. See ``applyLaunchStateIfNeeded(_:)``.
    private var didApplyLaunchState = false

    /// Automation/deep-link hook, checked once at startup: selects a task by
    /// id or exact name match at launch, overriding the default auto-select.
    /// e.g. `ARGUS_MAC_SELECT_TASK=my-task-name open macos/dist/Argus.app`.
    private static let envSelectTask = ProcessInfo.processInfo.environment["ARGUS_MAC_SELECT_TASK"]

    /// Automation/deep-link hook, checked once at startup: sets the initial
    /// detail tab (`terminal`|`diff`|`files`|`info`) regardless of which task
    /// ends up selected. Unrecognized values are ignored.
    private static let envInitialTab = ProcessInfo.processInfo.environment["ARGUS_MAC_INITIAL_TAB"]
        .flatMap(DetailTab.init(envValue:))

    /// Live terminal controllers, cached by task ID so switching tasks in the
    /// sidebar and back preserves scrollback. Torn down when the task is deleted
    /// (``pruneTerminalControllers(keeping:)``) or the client is rebuilt.
    private var terminalControllers: [String: TerminalController] = [:]

    init(preferences: Preferences = Preferences()) {
        self.preferences = preferences
        self.notifyOnNeedsInput = preferences.notifyOnNeedsInput
        self.notifyOnIdle = preferences.notifyOnIdle
        self.showMenuBarExtra = preferences.showMenuBarExtra
        self.workspaceFilter = WorkspaceFilter(showHeraManaged: preferences.showHeraManaged)
        self.workspaceFolds = WorkspaceFolds(
            collapsedSections: Set(preferences.collapsedSections ?? ["§archived"]),
            openFolds: Set(preferences.openFolds))
        self.isSplit = preferences.splitDetail
        self.terminalFontSize = preferences.terminalFontSize
        self.notificationManager.onSelectTask = { [weak self] id in
            self?.selectTask(id)
        }
    }

    // MARK: - Selection helpers

    var selectedTask: ArgusTask? {
        guard let id = selectedTaskID else { return nil }
        return tasks.first { $0.id == id }
    }

    /// Looks up a task by id outside the `selectedTaskID`-scoped
    /// ``selectedTask``. Used by the Terminal tab's local key monitor to
    /// resolve "the task currently showing in this terminal" (via
    /// `TerminalController.taskID`) for its Cmd+Shift+U open-PR fallback
    /// (add-mac-keybinding-parity Stage 5) — the terminal's bound task
    /// isn't necessarily `selectedTask` the instant a rebuild is in
    /// flight, so this looks it up directly rather than assuming they
    /// match.
    func task(withID id: String) -> ArgusTask? {
        tasks.first { $0.id == id }
    }

    // MARK: - Grouping (drives the sidebar sections)

    /// Active = not archived and pending or in_progress. Feeds the launch
    /// auto-select fallback (``applyLaunchStateIfNeeded(_:)``) and the
    /// menu-bar dropdown (``MenuBarContent``) — both want "tasks currently
    /// doing something", independent of the sidebar's project-folder layout.
    var activeTasks: [ArgusTask] {
        tasks.filter { !$0.archived && ($0.taskStatus == .pending || $0.taskStatus == .inProgress) }
    }

    var archivedTasks: [ArgusTask] {
        tasks.filter { $0.archived }
    }

    // MARK: - Connection lifecycle

    /// (Re)builds the client from the current preferences and restarts the event
    /// stream + fallback poll. Safe to call repeatedly — cancels any in-flight
    /// work first.
    func connect() {
        stop()
        connection = .connecting
        // A rebuilt client may point at a different server/token, so drop every
        // cached terminal controller (each holds its own client) and reset the
        // event cursor.
        teardownTerminalControllers()
        eventSession = EventsStreamSession()
        do {
            let newClient = try makeClient()
            if client?.config != newClient.config {
                configFileError = ""
            }
            client = newClient
        } catch {
            client = nil
            configFileError = ""
            connection = .error(Self.describe(error))
            return
        }
        _Concurrency.Task { [weak self] in await self?.loadConfigNames() }
        startEventStream()
        startFallbackPoll()
        startUsagePoll()
        startHeraPulse()
    }

    // MARK: - Terminal controllers

    /// Returns the cached terminal controller for a task, creating it on first
    /// use. Returns nil when there is no live client (not connected yet).
    func terminalController(for taskID: String) -> TerminalController? {
        if let existing = terminalControllers[taskID] { return existing }
        guard let client else { return nil }
        let controller = TerminalController(taskID: taskID, client: client, fontSize: terminalFontSize)
        // The Terminal tab's local key monitor (`FocusTakingTerminalView`,
        // add-mac-keybinding-parity Stage 5) needs both this controller
        // (to run the scroll/copy actions) and this AppState (to run the
        // task-switch/tab-cycle/open-PR actions) — wired here, the one
        // place that constructs the view's backing controller, rather than
        // widening `TerminalController`'s own init signature for it.
        if let view = controller.terminalView as? FocusTakingTerminalView {
            view.controller = controller
            view.appState = self
        }
        terminalControllers[taskID] = controller
        return controller
    }

    /// Tears down controllers whose task no longer exists.
    private func pruneTerminalControllers(keeping ids: Set<String>) {
        for (id, controller) in terminalControllers where !ids.contains(id) {
            controller.teardown()
            terminalControllers[id] = nil
        }
    }

    private func teardownTerminalControllers() {
        for controller in terminalControllers.values { controller.teardown() }
        terminalControllers.removeAll()
    }

    /// Retry after a connection failure (wired to the banner's Retry button).
    func retry() {
        connect()
    }

    /// Cancels the event stream, any in-flight snapshot, and the fallback poll.
    /// Called on reconnect and can be used at teardown.
    func stop() {
        configRefreshID = nil
        eventStreamTask?.cancel()
        eventStreamTask = nil
        snapshotTask?.cancel()
        snapshotTask = nil
        fallbackPollTask?.cancel()
        fallbackPollTask = nil
        usagePollTask?.cancel()
        usagePollTask = nil
        heraPulseTask?.cancel()
        heraPulseTask = nil
        eventBuffering = false
        eventBuffer.removeAll()
    }

    /// Brings the app forward, selects a task, and shows its live terminal.
    /// Wired to notification taps and the menu-bar task list.
    func selectTask(_ id: String) {
        NSApplication.shared.activate(ignoringOtherApps: true)
        reveal(id)
        activeDetailTab = .terminal
    }

    /// Selects a task and makes sure the sidebar is actually showing its row.
    func reveal(_ id: String) {
        sidebarMode = .tasks
        if !visibleTaskOrder.contains(id) {
            if !workspaceSections.contains(where: { section in
                (section.active + section.review + section.done).contains { $0.id == id }
            }) {
                workspaceFilter.text = ""
                workspaceFilter.states = []
            }
            workspaceFolds = WorkspaceBuilder.revealing(id, in: workspaceSections, folds: workspaceFolds)
        }
        selectedTaskID = id
    }

    func focusFilter() {
        sidebarMode = .tasks
        filterFocusRequest += 1
    }

    func toggleSection(_ id: String) {
        if workspaceFolds.collapsedSections.contains(id) {
            workspaceFolds.collapsedSections.remove(id)
        } else {
            workspaceFolds.collapsedSections.insert(id)
        }
    }

    func toggleFold(_ id: String) {
        if workspaceFolds.openFolds.contains(id) {
            workspaceFolds.openFolds.remove(id)
        } else {
            workspaceFolds.openFolds.insert(id)
        }
    }

    func toggleStateFilter(_ state: TaskAttention) {
        if workspaceFilter.states.contains(state) {
            workspaceFilter.states.remove(state)
        } else {
            workspaceFilter.states.insert(state)
        }
    }

    /// Shows `tab`; in split view a non-terminal tab lands in the right-hand pane.
    func showTab(_ tab: DetailTab) {
        if isSplit && tab != .terminal { splitTab = tab }
        activeDetailTab = tab
    }

    func toggleSplit() {
        isSplit.toggle()
        if isSplit && activeDetailTab != .terminal { splitTab = activeDetailTab }
    }

    func adjustTerminalFont(by delta: Double) {
        terminalFontSize = delta == 0 ? 12 : min(24, max(9, terminalFontSize + delta))
    }

    /// Opens the New Task sheet (from the menu-bar item), bringing the app
    /// forward first.
    func requestNewTask() {
        NSApplication.shared.activate(ignoringOtherApps: true)
        isPresentingNewTask = true
    }

    /// Selects a role in the Hera-tree sidebar mode. Does NOT touch
    /// ``selectedTaskID``/``activeDetailTab`` — the sidebar stays in
    /// Hera-tree mode and Stage 5's dual-pane view reacts to this id (plus
    /// ``activeHeraOrchestrator``) instead.
    func selectHeraRole(_ roleID: Int64) {
        selectedHeraRoleID = roleID
    }

    // MARK: - Data fetch

    /// Fetches `/api/tasks` and applies it as the authoritative baseline: the
    /// task list, the terminal-controller pruning, and a wholesale rebuild of the
    /// needs-input set (so a badge/marker can never drift from the server's
    /// truth). Silent — it never posts notifications; those fire only on live
    /// `session.*` edges. Used for the initial/reconnect snapshot, after task
    /// actions, and by the fallback poll.
    func refreshOnce() async {
        guard let client else { return }
        do {
            // "all" so archived tasks are present for the collapsed section.
            let fetched = try await client.tasks(archived: "all")
            applySnapshot(fetched)
            connection = .connected
        } catch is CancellationError {
            return
        } catch {
            connection = .error(Self.describe(error))
            return
        }
        await refreshHeraManagedTaskIDs()
    }

    /// Best-effort refresh of ``heraManagedTaskIDs`` from `GET /api/hera`.
    /// Silent on failure (mirrors ``fetchLinks(taskID:)``'s non-throwing
    /// pattern) — a stale hera-managed set just leaves the sidebar toggle's
    /// filter a beat behind, never a hard error surfaced to the user.
    private func refreshHeraManagedTaskIDs() async {
        guard let client else { return }
        guard let roster = try? await client.heraRoster() else { return }
        var ids: Set<String> = []
        for orch in roster.orchestrators {
            for role in orch.roles where role.live && !role.taskID.isEmpty {
                ids.insert(role.taskID)
            }
        }
        for role in roster.freelance where role.live && !role.taskID.isEmpty {
            ids.insert(role.taskID)
        }
        heraManagedTaskIDs = ids
    }

    /// Applies a fresh `/api/tasks` result: replaces the list, prunes dead
    /// terminal controllers, and rebuilds the needs-input set from the server's
    /// per-task `needs_input` flags.
    private func applySnapshot(_ fetched: [ArgusTask]) {
        tasks = fetched
        pruneTerminalControllers(keeping: Set(fetched.map(\.id)))
        let rebuilt = Set(fetched.filter { $0.needsInput && !$0.archived }.map(\.id))
        // Clear any stale notifications for tasks that no longer need input.
        for gone in needsInputTaskIDs.subtracting(rebuilt) {
            notificationManager.clearNeedsInput(taskID: gone)
        }
        needsInputTaskIDs = rebuilt
        updateBadge()
        applyLaunchStateIfNeeded(fetched)
    }

    /// Deterministic launch-state defaults, applied once on the first task
    /// snapshot to land after launch so the window never opens on an empty
    /// detail pane:
    ///  - `ARGUS_MAC_SELECT_TASK` (id or exact name match), if set, wins over
    ///    the default auto-select.
    ///  - Otherwise, auto-selects the most recently created `in_progress`
    ///    task, falling back to the first task in the Active section
    ///    (``activeTasks``).
    ///  - `ARGUS_MAC_INITIAL_TAB`, if set to a recognized tab, is applied
    ///    regardless of which task (if any) got selected.
    /// A pre-existing selection (e.g. from a prior snapshot or user click
    /// racing this one) is left untouched.
    private func applyLaunchStateIfNeeded(_ fetched: [ArgusTask]) {
        guard !didApplyLaunchState, !fetched.isEmpty else { return }
        didApplyLaunchState = true

        if let tab = Self.envInitialTab {
            showTab(tab)
        }
        switch ProcessInfo.processInfo.environment["ARGUS_MAC_PALETTE"] {
        case "jump": palette = .jump
        case "commands": palette = .commands
        default: break
        }
        if ProcessInfo.processInfo.environment["ARGUS_MAC_SIDEBAR"] == "teams" { sidebarMode = .hera }
        if ProcessInfo.processInfo.environment["ARGUS_MAC_SPLIT"] == "1", !isSplit { toggleSplit() }

        guard selectedTaskID == nil else { return }

        if let want = Self.envSelectTask,
           let match = fetched.first(where: { $0.id == want || $0.name == want }) {
            selectedTaskID = match.id
            return
        }

        let inProgress = fetched.filter { !$0.archived && $0.taskStatus == .inProgress }
        if let mostRecent = inProgress.max(by: { $0.createdAt < $1.createdAt }) {
            selectedTaskID = mostRecent.id
        } else if let firstActive = activeTasks.first {
            selectedTaskID = firstActive.id
        }
    }

    /// Fetches links (PR / branch URLs) for a task's Info tab. Non-throwing:
    /// a failure yields an empty list rather than surfacing an error.
    func launchPolicies() async -> [LaunchPolicyStatus] {
        (try? await client?.launchPolicies()) ?? []
    }

    func launchPreview(project: String, backend: String, account: String) async -> LaunchRoute? {
        try? await client?.launchPreview(project: project, backend: backend, account: account)
    }

    func taskLaunchRoute(taskID: String) async -> LaunchRoute? {
        try? await client?.taskLaunchRoute(taskID: taskID)
    }

    func fetchLinks(taskID: String) async -> [Link] {
        guard let client else { return [] }
        return (try? await client.links(taskID: taskID)) ?? []
    }

    // MARK: - Git surfaces (Diff / Files tabs)
    //
    // Thin throwing wrappers over the ArgusKit git endpoints. Views own their
    // own loading/error state (see ``DiffTabModel`` / ``FilesTabModel``); these
    // just gate on a live client and run off the caller's task. `ArgusClient` is
    // Sendable and actor-free, so the awaits hop off the main actor for the URL
    // round-trip and resume back here.

    func gitStatus(taskID: String) async throws -> GitStatus {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.gitStatus(taskID: taskID)
    }

    func gitDiff(taskID: String, path: String) async throws -> GitDiff {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.gitDiff(taskID: taskID, path: path)
    }

    func fileTree(taskID: String, dir: String = "") async throws -> FileTree {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.fileTree(taskID: taskID, dir: dir)
    }

    // MARK: - Hera / Schedules / System surfaces
    //
    // Same shape as the git surfaces above: thin throwing wrappers gated on a
    // live client. Views (``HeraTreeSidebar``, ``SchedulesView``,
    // ``SystemView``) own their own loading/error/polling state.

    /// `GET /api/hera` — the read-only orchestration roster.
    func heraRoster() async throws -> HeraRoster {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.heraRoster()
    }

    /// Same fetch as ``heraRoster()``, but also caches the result as
    /// ``currentHeraRoster`` for ``activeHeraOrchestrator`` and the Hera-tree
    /// sidebar. Called from that view's own poll loop.
    @discardableResult
    func refreshHeraRoster() async throws -> HeraRoster {
        let roster = try await heraRoster()
        currentHeraRoster = roster
        return roster
    }

    var sandboxPendingCount = 0

    func sandboxProposals() async throws -> [SandboxProposal] {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        let ps = try await client.sandboxProposals(status: "pending")
        sandboxPendingCount = ps.count
        return ps
    }

    func approveSandboxProposal(id: String, _ req: SandboxApproveRequest) async throws -> SandboxApproveResult {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.approveSandboxProposal(id: id, req)
    }

    func rejectSandboxProposal(id: String) async throws {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        try await client.rejectSandboxProposal(id: id)
    }

    func schedules() async throws -> [Schedule] {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.schedules()
    }

    @discardableResult
    func createSchedule(_ req: ScheduleRequest) async throws -> Schedule {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.createSchedule(req)
    }

    @discardableResult
    func updateSchedule(id: String, _ req: ScheduleRequest) async throws -> Schedule {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.updateSchedule(id: id, req)
    }

    func deleteSchedule(id: String) async throws {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        try await client.deleteSchedule(id: id)
    }

    @discardableResult
    func runSchedule(id: String) async throws -> String {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.runSchedule(id: id)
    }

    /// `GET /api/status` — the daemon's at-a-glance counts.
    func daemonStatus() async throws -> DaemonStatus {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.status()
    }

    /// `GET /api/system-metrics` — the cached host-load snapshot.
    func systemMetrics() async throws -> SystemMetrics {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.systemMetrics()
    }

    /// Re-fetches `/api/config` (wired to the System panel's Reload button).
    func reloadConfig() async {
        await loadConfigNames()
    }

    /// Runs a Settings admin call against the live client.
    func withClient<T>(_ body: (ArgusClient) async throws -> T) async throws -> T {
        guard let client else { throw ArgusError.invalidResponse("Not connected to the daemon.") }
        return try await body(client)
    }

    /// Reloads the cached project, backend and account lists the New Task sheet reads,
    /// and tells the Settings panes to refetch.
    func settingsAdminDidChange() async {
        settingsAdminRevision += 1
        await loadConfigNames()
    }

    // MARK: - Task lifecycle actions

    /// Creates a task from the New Task sheet. Throws (rather than routing
    /// through ``showActionError``) so the sheet can show an inline,
    /// input-preserving error instead of a toast. On success, refreshes,
    /// selects the new task, and switches the detail pane to Terminal.
    func createTask(_ req: CreateTaskRequest) async throws -> String {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        let resp = try await client.createTask(req)
        await refreshOnce()
        selectedTaskID = resp.id
        activeDetailTab = .terminal
        return resp.id
    }

    /// `POST /api/tasks/{id}/stop` — called after the Stop confirmation.
    func stop(_ task: ArgusTask) async {
        await perform(task, label: "stop") { try await $0.stopTask(id: task.id) }
    }

    func restart(_ task: ArgusTask) async {
        await perform(task, label: "restart") { _ = try await $0.restartTask(id: task.id) }
    }

    func resume(_ task: ArgusTask) async {
        await perform(task, label: "resume") { _ = try await $0.resumeTask(id: task.id) }
    }

    /// Archiving the selected task moves it out of the sidebar's default
    /// (collapsed-archive) view, so clear the selection rather than leaving
    /// the detail pane pointed at a task that just left the visible list.
    func archive(_ task: ArgusTask) async {
        let neighbor = neighborSelection(excluding: task.id)
        await perform(task, label: "archive") { try await $0.archiveTask(id: task.id) }
        if selectedTaskID == task.id { selectedTaskID = neighbor }
    }

    func unarchive(_ task: ArgusTask) async {
        await perform(task, label: "unarchive") { try await $0.unarchiveTask(id: task.id) }
    }

    /// `POST /api/tasks/{id}/status` — the sidebar row context menu's
    /// status-advance/status-revert actions (mirrors the TUI's `s`/`S` keys).
    /// Callers pass ``TaskStatus/advanced()``/``TaskStatus/reverted()``;
    /// those clamp at the ladder's ends, so this is always a well-formed
    /// transition (or a harmless no-op at `.complete`/`.pending`).
    func setStatus(_ task: ArgusTask, to status: TaskStatus) async {
        await perform(task, label: "update status") {
            try await $0.setStatus(id: task.id, status: status.rawValue)
        }
    }

    func setPinned(_ task: ArgusTask, pinned: Bool) async {
        await perform(task, label: pinned ? "pin" : "unpin") {
            try await $0.pinTask(id: task.id, pinned: pinned)
        }
    }

    func rename(_ task: ArgusTask, to name: String) async {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        await perform(task, label: "rename") { try await $0.renameTask(id: task.id, name: trimmed) }
    }

    /// `POST /api/tasks/{id}/fork` — mirrors ``createTask(_:)``'s post-success
    /// UX (select + switch to Terminal) since a fork is effectively a new task.
    func fork(_ task: ArgusTask) async {
        guard let client else { return }
        do {
            let resp = try await client.forkTask(id: task.id)
            Self.log.info("[task] forked \(task.id, privacy: .public) -> \(resp.id, privacy: .public)")
            await refreshOnce()
            selectedTaskID = resp.id
            activeDetailTab = .terminal
        } catch {
            Self.log.error("[task] fork \(task.id, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to fork \"\(task.name)\": \(Self.describe(error))")
        }
    }

    /// `DELETE /api/tasks/{id}` — called after the Delete confirmation. Clears
    /// the selection up front; ``refreshOnce()``'s existing
    /// ``pruneTerminalControllers(keeping:)`` pass tears down the terminal
    /// controller once the deleted id drops out of the fetched list.
    func delete(_ task: ArgusTask) async {
        if selectedTaskID == task.id { selectedTaskID = neighborSelection(excluding: task.id) }
        await perform(task, label: "delete") { try await $0.deleteTask(id: task.id) }
    }

    /// The row to land on when `id` leaves the list, so the detail pane never goes blank.
    private func neighborSelection(excluding id: String) -> String? {
        let order = visibleTaskOrder
        guard let index = order.firstIndex(of: id) else { return nil }
        if index + 1 < order.count { return order[index + 1] }
        return index > 0 ? order[index - 1] : nil
    }

    /// Opens the task's worktree root in Finder — the mac equivalent of the
    /// TUI's "open repo" action. Mirrors ``FilesTab``'s per-file "Reveal in
    /// Finder" (`NSWorkspace.shared.selectFile`), but for the whole worktree
    /// root rather than one file, so it uses `open(_:)` instead. A missing or
    /// empty `worktreePath` (a task whose worktree was never created, or one
    /// already torn down) is a silent no-op rather than opening garbage.
    func openRepo(_ task: ArgusTask) {
        guard let path = task.worktreePath, !path.isEmpty else { return }
        NSWorkspace.shared.open(URL(fileURLWithPath: path))
    }

    /// Opens the task's pull request in the default browser — the mac
    /// equivalent of ``DetailHeaderChips``'s `PRChip` tap handler, reachable
    /// from a shortcut instead of a click. Fetches the task's links fresh
    /// (mirroring ``fetchLinks(taskID:)``'s own no-cache behavior) and opens
    /// the first PR link found. No PR for this task is a normal, expected
    /// outcome — surfaced via the same non-blocking ``actionError`` banner
    /// every other action failure uses, not a crash or a silent no-op.
    func openPR(for task: ArgusTask) async {
        let links = await fetchLinks(taskID: task.id)
        guard let prLink = links.first(where: { $0.isPR }), let url = prLink.webURL else {
            showActionError("No PR found for \u{201C}\(task.name)\u{201D}.")
            return
        }
        NSWorkspace.shared.open(url)
    }

    /// Cycles to the next task waiting on the user, in sidebar order.
    func jumpToNextNeedsInput() {
        let orderedIDs = WorkspaceBuilder.visibleOrder(
            WorkspaceBuilder.build(tasks: tasks), folds: WorkspaceFolds(collapsedSections: []), forceOpen: true)
        guard let next = NeedsInputNavigation.next(orderedIDs: orderedIDs,
                                                    needingInput: needsInputTaskIDs,
                                                    current: selectedTaskID) else { return }
        reveal(next)
        activeDetailTab = .terminal
    }

    func selectPreviousTask() { stepSelection(.previous) }

    func selectNextTask() { stepSelection(.next) }

    private func stepSelection(_ direction: TaskNavigation.Direction) {
        guard let next = TaskNavigation.adjacent(orderedIDs: visibleTaskOrder,
                                                  current: selectedTaskID,
                                                  direction: direction) else { return }
        selectedTaskID = next
    }

    /// The Terminal tab's Cmd+Left/Cmd+Right "pane focus" shortcut
    /// (spec.md "Switch pane focus via Cmd+Left/Right without PTY leak").
    /// The mac app has no split-pane terminal view to move focus between
    /// (design.md's Stage 5 resolution notes `TerminalController.swift`
    /// has zero "pane" concept) — cycling the detail pane's active tab
    /// through the same Terminal→Diff→Files→Info order Stage 2's Cmd+1-4
    /// direct-select shortcuts already use is the closest structural
    /// analog. Wraps at both ends (``CyclicSelection``, ArgusKit); `true`
    /// cycles forward (Cmd+Right), `false` backward (Cmd+Left).
    func cycleDetailTab(forward: Bool) {
        showTab(CyclicSelection.step(Self.detailTabCycleOrder, current: activeDetailTab, forward: forward))
    }

    private static let detailTabCycleOrder: [DetailTab] = DetailTab.allCases

    /// `POST /api/maintenance/prune-completed` — removes every completed
    /// task, its worktree, and branch, and sweeps orphaned worktree
    /// directories. Mirrors the TUI's Ctrl+R "Prune completed tasks" action,
    /// reached here from the toolbar's overflow menu after a confirmation
    /// dialog (``AppState/PendingConfirmation/pruneCompleted``). Same
    /// success/failure shape as ``perform(_:label:_:)`` (refresh on success,
    /// ``showActionError`` on failure) but not task-scoped, so it can't reuse
    /// that helper directly.
    func pruneCompleted() async {
        guard let client else { return }
        do {
            _ = try await client.pruneCompleted()
            Self.log.info("[prune] completed tasks pruned")
            await refreshOnce()
        } catch {
            Self.log.error("[prune] failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to prune completed tasks: \(Self.describe(error))")
        }
    }

    // MARK: - Merge-safety cleanup actions

    func openCleanup() {
        cleanupOutcome = nil
        cleanupError = nil
        isPresentingCleanup = true
        startCleanupCompute()
    }

    func closeCleanup() {
        cleanupPollTask?.cancel()
        cleanupPollTask = nil
        isPresentingCleanup = false
    }

    /// Starts a classification pass and polls the list until the daemon reports it finished.
    func startCleanupCompute() {
        guard let client else {
            cleanupError = "Not connected to the daemon."
            return
        }
        cleanupPollTask?.cancel()
        cleanupError = nil
        cleanupPollTask = _Concurrency.Task { [weak self] in
            do {
                try await client.computeCleanupCandidates()
                Self.log.info("[cleanup] compute started")
                while !_Concurrency.Task.isCancelled {
                    let list = try await client.cleanupCandidates()
                    guard let self else { return }
                    self.cleanupList = list
                    Self.log.debug("[cleanup] poll: \(list.candidates.count) candidates, \(list.pendingCount) pending, computing=\(list.computing)")
                    if !list.computing { break }
                    try await _Concurrency.Task.sleep(for: .seconds(1))
                }
                Self.log.info("[cleanup] compute finished")
            } catch is CancellationError {
            } catch {
                Self.log.error("[cleanup] compute failed: \(String(describing: error), privacy: .public)")
                self?.cleanupError = Self.describe(error)
            }
        }
    }

    func requestCleanSafe() {
        let count = cleanupList?.safeCount ?? 0
        guard count > 0, !isCleaning else { return }
        pendingConfirmation = .cleanSafeCandidates(count: count)
    }

    /// Cleans every cached-safe task, then re-reads the list so each task's fate can be shown.
    func cleanSafeCandidates() async {
        guard let client, let before = cleanupList?.candidates else { return }
        isCleaning = true
        defer { isCleaning = false }
        do {
            let result = try await client.cleanCleanupCandidates(scope: .safe)
            let after = try await client.cleanupCandidates()
            cleanupList = after
            cleanupOutcome = CleanupOutcome.diff(before: before, after: after.candidates, result: result)
            Self.log.info("[cleanup] clean ok: cleaned=\(result.cleaned) skipped=\(result.skipped)")
            await refreshOnce()
        } catch {
            Self.log.error("[cleanup] clean failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to clean up merged work: \(Self.describe(error))")
        }
    }

    // MARK: - Usage, messages, daemon-wide actions

    /// `/api/usage` is a cache read on the daemon, so a slow poll is enough.
    private func startUsagePoll() {
        usagePollTask = _Concurrency.Task { [weak self] in
            while !_Concurrency.Task.isCancelled {
                if let client = self?.client {
                    do {
                        self?.usage = try await client.usage()
                        Self.log.debug("[usage] poll ok")
                    } catch is CancellationError {
                        break
                    } catch {
                        Self.log.error("[usage] poll failed: \(String(describing: error), privacy: .public)")
                    }
                }
                try? await _Concurrency.Task.sleep(for: .seconds(120))
            }
        }
    }

    func heraMessages(taskID: String) async throws -> [HeraMessage] {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.heraMessages(taskID: taskID, limit: 200).messages
    }

    func inbox(taskID: String) async throws -> Inbox {
        guard let client else { throw ArgusError.invalidResponse("not connected") }
        return try await client.inbox(taskID: taskID, unreadOnly: false, limit: 200)
    }

    func taskContext(taskID: String) async -> TaskContext? {
        guard let client else { return nil }
        return try? await client.taskContext(taskID: taskID)
    }

    func stopAllSessions() async {
        guard let client else { return }
        do {
            _ = try await client.stopAllSessions()
            Self.log.info("[stop-all] all sessions stopped")
            await refreshOnce()
        } catch {
            Self.log.error("[stop-all] failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to stop all sessions: \(Self.describe(error))")
        }
    }

    func discardFile(_ task: ArgusTask, path: String) async {
        guard let client else { return }
        do {
            _ = try await client.discardFile(taskID: task.id, path: path, deleteUntracked: true)
            gitRevision += 1
            Self.log.info("[discard] \(task.id, privacy: .public) discarded \(path, privacy: .public)")
        } catch {
            Self.log.error("[discard] \(task.id, privacy: .public) \(path, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to discard \(path): \(Self.describe(error))")
        }
    }

    /// Bumped after a mutation to the worktree so the Changes tab reloads.
    private(set) var gitRevision = 0

    // MARK: - Hera mutations

    func setHeraKanban(_ orch: HeraOrchestrator, status: String) async {
        await heraMutation("move \"\(orch.name)\"") { try await $0.setHeraKanban(orchID: orch.id, status: status) }
    }

    func setHeraPinned(_ orch: HeraOrchestrator, pinned: Bool) async {
        await heraMutation("\(pinned ? "pin" : "unpin") \"\(orch.name)\"") {
            try await $0.setHeraPinned(.orchestrator(orch.id), pinned: pinned)
        }
    }

    func setHeraArchived(_ orch: HeraOrchestrator, archived: Bool) async {
        await heraMutation("\(archived ? "archive" : "unarchive") \"\(orch.name)\"") {
            try await $0.setHeraArchived(.orchestrator(orch.id), archived: archived)
        }
    }

    func setHeraArchived(_ role: HeraRole, archived: Bool) async {
        await heraMutation("\(archived ? "hide" : "unhide") \"\(role.name)\"") {
            try await $0.setHeraArchived(.role(role.roleID), archived: archived)
        }
    }

    func renameHera(_ target: HeraRenameTarget, to name: String) async {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed != target.currentName else { return }
        await heraMutation("rename \"\(target.currentName)\"") {
            try await $0.renameHera(target.target, to: trimmed)
        }
    }

    func setHeraRoleStatus(_ role: HeraRole, status: String) async {
        await heraMutation("update \"\(role.name)\"") { try await $0.setHeraRoleStatus(roleID: role.roleID, status: status) }
    }

    /// Fetches what a nuke would remove, then asks for confirmation with those numbers.
    func requestNuke(_ orch: HeraOrchestrator) async {
        guard let client else { return }
        do {
            let preview = try await client.heraNukePreview(orchID: orch.id)
            pendingConfirmation = .nukeOrchestrator(orch, preview.preview)
            Self.log.info("[hera] nuke preview for orch \(orch.id) ready")
        } catch {
            Self.log.error("[hera] nuke preview for orch \(orch.id) failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to preview nuke of \"\(orch.name)\": \(Self.describe(error))")
        }
    }

    func nuke(_ orch: HeraOrchestrator) async {
        await heraMutation("nuke \"\(orch.name)\"") { _ = try await $0.nukeHeraOrchestrator(orchID: orch.id) }
    }

    func nuke(_ role: HeraRole) async {
        await heraMutation("nuke \"\(role.name)\"") { try await $0.nukeHeraRole(roleID: role.roleID) }
    }

    private func heraMutation(_ label: String, _ body: (ArgusClient) async throws -> Void) async {
        guard let client else { return }
        do {
            try await body(client)
            Self.log.info("[hera] \(label, privacy: .public) ok")
            _ = try? await refreshHeraRoster()
            await refreshOnce()
        } catch {
            Self.log.error("[hera] \(label, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to \(label): \(Self.describe(error))")
        }
    }

    // MARK: - Hera boards

    /// One loop on the Hera cadence: fleet counts plus any board on screen.
    /// Slows to every sixth tick while the app is in the background.
    private func startHeraPulse() {
        heraPulseTask = _Concurrency.Task { [weak self] in
            var tick = 0
            while !_Concurrency.Task.isCancelled {
                guard let self else { return }
                if NSApp.isActive || tick % 6 == 0 {
                    await self.refreshDecisionCounts()
                    for roleID in self.watchedBoards.keys {
                        await self.loadBoard(roleID: roleID)
                    }
                }
                tick += 1
                try? await _Concurrency.Task.sleep(for: .seconds(5))
            }
        }
    }

    func refreshDecisionCounts() async {
        guard let client else { return }
        do {
            let counts = try await client.heraDecisionCounts()
            if counts.total != decisionCounts?.total || counts.decisions != decisionCounts?.decisions {
                Self.log.info("[board] counts decisions=\(counts.decisions) fyis=\(counts.fyis) total=\(counts.total)")
            }
            decisionCounts = counts
            lastDecisionCountsError = nil
            updateBadge()
        } catch is CancellationError {
            return
        } catch {
            let message = Self.describe(error)
            if message != lastDecisionCountsError {
                Self.log.error("[board] counts failed: \(message, privacy: .public)")
            }
            lastDecisionCountsError = message
        }
    }

    func boardSession(_ roleID: Int64) -> HeraBoardSession {
        boardSessions[roleID] ?? HeraBoardSession()
    }

    /// Registers a board as on screen so the pulse keeps it fresh.
    func watchBoard(_ roleID: Int64) {
        watchedBoards[roleID, default: 0] += 1
    }

    func unwatchBoard(_ roleID: Int64) {
        guard let count = watchedBoards[roleID] else { return }
        watchedBoards[roleID] = count > 1 ? count - 1 : nil
    }

    func loadBoard(roleID: Int64) async {
        guard let client else { return }
        do {
            let board = try await client.heraBoard(roleID: roleID)
            boardSessions[roleID, default: HeraBoardSession()].applySnapshot(board)
            boardErrors[roleID] = nil
            Self.log.debug("[board] load role=\(roleID) items=\(board.items.count) unread=\(board.unreadCount)")
        } catch is CancellationError {
            return
        } catch {
            let message = Self.describe(error)
            if boardErrors[roleID] != message {
                Self.log.error("[board] load role=\(roleID) failed: \(message, privacy: .public)")
            }
            boardErrors[roleID] = message
        }
    }

    func setBoardChoice(roleID: Int64, itemID: Int64, _ choice: String) {
        boardSessions[roleID]?.setChoice(itemID, choice)
    }

    func setBoardNote(roleID: Int64, itemID: Int64, _ note: String) {
        boardSessions[roleID]?.setNote(itemID, note)
    }

    func acceptBoardUpdate(roleID: Int64, itemID: Int64) {
        boardSessions[roleID]?.acceptUpdate(itemID)
    }

    func discardBoardEntry(roleID: Int64, itemID: Int64) {
        boardSessions[roleID]?.discard(itemID)
    }

    /// Sends one decision answer. The payload and its action id are frozen
    /// before the first send, so a retry after an unknown outcome is replayed
    /// by the daemon instead of answering twice.
    func submitDecision(roleID: Int64, itemID: Int64) async {
        guard let client, !boardSubmitting.contains(itemID) else { return }
        var session = boardSession(roleID)
        let sent = session.prepareAnswers([itemID]) { HeraBoardActionID.make() }
        boardSessions[roleID] = session
        guard !sent.isEmpty else { return }
        boardSubmitting.insert(itemID)
        defer { boardSubmitting.remove(itemID) }
        do {
            let response = try await client.answerHeraDecisions(roleID: roleID, answers: sent)
            boardSessions[roleID]?.applyAnswers(response, sent: sent)
            let outcomes = response.results.map(\.outcome).joined(separator: ",")
            Self.log.info("[board] answer role=\(roleID) item=\(itemID) outcomes=\(outcomes, privacy: .public)")
            await refreshDecisionCounts()
        } catch {
            let definitive = (error as? ArgusError)?.isDefinitiveBoardRefusal ?? false
            boardSessions[roleID]?.applyAnswerFailure(sent: sent, definitive: definitive,
                                                       message: Self.describe(error))
            Self.log.error("[board] answer role=\(roleID) item=\(itemID) failed definitive=\(definitive): \(String(describing: error), privacy: .public)")
            if definitive { showActionError("The answer was refused: \(Self.describe(error))") }
        }
    }

    func setBoardItemRead(roleID: Int64, _ item: HeraBoardItem, read: Bool, quiet: Bool = false) async {
        await boardWrite(roleID: roleID, item, label: read ? "mark read" : "mark unread", quiet: quiet) {
            try await $0.setHeraBoardItemRead(roleID: roleID, itemID: item.id, read: read,
                                              expectedUpdatedAt: item.updatedAt)
        }
    }

    func setBoardItemDeferred(roleID: Int64, _ item: HeraBoardItem, deferred: Bool) async {
        await boardWrite(roleID: roleID, item, label: deferred ? "defer" : "restore") {
            try await $0.setHeraBoardItemDeferred(roleID: roleID, itemID: item.id, deferred: deferred,
                                                  expectedUpdatedAt: item.updatedAt)
        }
    }

    /// Called after the Dismiss confirmation.
    func dismissBoardItem(roleID: Int64, _ item: HeraBoardItem) async {
        await boardWrite(roleID: roleID, item, label: "dismiss") {
            try await $0.dismissHeraBoardItem(roleID: roleID, itemID: item.id, expectedUpdatedAt: item.updatedAt)
        }
    }

    private func boardWrite(roleID: Int64, _ item: HeraBoardItem, label: String, quiet: Bool = false,
                            _ body: (ArgusClient) async throws -> HeraBoardWriteResult) async {
        guard let client else { return }
        do {
            let result = try await body(client)
            boardSessions[roleID]?.applyWrite(result)
            Self.log.info("[board] \(label, privacy: .public) role=\(roleID) item=\(item.id) ok unread=\(result.unreadCount)")
            await refreshDecisionCounts()
        } catch {
            Self.log.error("[board] \(label, privacy: .public) role=\(roleID) item=\(item.id) failed: \(String(describing: error), privacy: .public)")
            switch (error as? ArgusError)?.heraBoardWriteFailure {
            case .revisionConflict, .alreadyResolved, .notFound:
                await loadBoard(roleID: roleID)
                if !quiet { showActionError("\u{201C}\(item.subject)\u{201D} changed since it was loaded, so the board was refreshed.") }
            default:
                if !quiet { showActionError("Failed to \(label) \u{201C}\(item.subject)\u{201D}: \(Self.describe(error))") }
            }
        }
    }

    /// Opens the cross-team Decide window on the coordinator with the most to decide.
    func openDecide() {
        NSApplication.shared.activate(ignoringOtherApps: true)
        let rows = decisionCounts?.roles ?? []
        if decideRoleID == nil || !rows.contains(where: { $0.roleID == decideRoleID }) {
            decideRoleID = rows.first { $0.decisions > 0 }?.roleID ?? rows.first { $0.total > 0 }?.roleID
                ?? rows.first?.roleID
        }
        isPresentingDecide = true
    }

    /// Cycles to the next coordinator with an open decision and opens its first one.
    func nextDecision() {
        let rows = decisionCounts?.roles ?? []
        guard let next = DecisionNavigation.next(rows, current: isPresentingDecide ? decideRoleID : nil) else {
            showActionError("No decisions are waiting on you.")
            return
        }
        NSApplication.shared.activate(ignoringOtherApps: true)
        decideRoleID = next
        isPresentingDecide = true
        decisionFocusRequest += 1
    }

    // MARK: - Claude session switcher

    /// Client-side mirror of the daemon's `Family.SessionSwitcher` guard that
    /// gates `/claude-sessions` / `/claude-session`. When `backends` (from
    /// `GET /api/backends`) knows the task's backend, its `session_switcher`
    /// is authoritative; otherwise an unset, `"claude"`, or custom backend
    /// name is treated as eligible and only the known non-Claude names are
    /// excluded. Lets the toolbar button hide itself without a doomed round
    /// trip; the daemon's own 400 (handled in
    /// ``openClaudeSessionPicker(for:)``) stays the final check.
    static func isLikelyClaudeBacked(_ task: ArgusTask, backends: [String: BackendInfo] = [:]) -> Bool {
        guard let name = task.backend, !name.isEmpty else { return true }
        if let switcher = backends[name]?.sessionSwitcher { return switcher }
        return !["codex", "pi", "opencode", "antigravity", "omp"].contains(name.lowercased())
    }

    /// Fetches the task's Claude sessions and opens the picker sheet on
    /// success — the sheet is never presented empty/broken. A 400 (the
    /// task's backend isn't Claude) or any other failure surfaces via
    /// ``ActionErrorBanner`` instead.
    func openClaudeSessionPicker(for task: ArgusTask) async {
        guard let client else { return }
        do {
            let (sessions, currentID) = try await client.claudeSessions(taskID: task.id)
            claudeSessionPicker = ClaudeSessionPickerState(task: task, sessions: sessions,
                                                            currentSessionID: currentID)
        } catch {
            if let argusError = error as? ArgusError, argusError.isBadRequest {
                showActionError("\"\(task.name)\" isn't a Claude-backed task — session switching isn't available.")
            } else {
                showActionError("Failed to load Claude sessions for \"\(task.name)\": \(Self.describe(error))")
            }
        }
    }

    /// Dismisses the Claude session picker sheet (its Cancel button, or after
    /// a successful switch).
    func dismissClaudeSessionPicker() {
        claudeSessionPicker = nil
    }

    /// Switches the task to a different Claude session. Both the
    /// `"switched"` and `"unchanged"` responses from
    /// ``ArgusClient/switchClaudeSession(taskID:sessionID:)`` are successful
    /// outcomes — either way the sheet dismisses with no further client
    /// action: a `"switched"` response means the daemon already stopped and
    /// restarted the task's live PTY, resuming with the new session, and the
    /// Terminal tab's existing SSE reconnect (`TerminalStreamSession`'s
    /// `exit {"rerendering":true}` path — the same mechanism an ordinary
    /// resize-triggered kick-restart already relies on) picks up the fresh
    /// session's output once the daemon's stream emits that exit. On
    /// failure the sheet stays open (so the user can pick something else or
    /// cancel) and the error surfaces via ``ActionErrorBanner``, matching
    /// every other task action's failure UX.
    func selectClaudeSession(_ session: ClaudeSession, for task: ArgusTask) async {
        guard let client else { return }
        do {
            _ = try await client.switchClaudeSession(taskID: task.id, sessionID: session.id)
            claudeSessionPicker = nil
        } catch {
            showActionError("Failed to switch Claude session for \"\(task.name)\": \(Self.describe(error))")
        }
    }

    /// Dismisses the action-error toast immediately (wired to its close
    /// button in ``ActionErrorBanner``).
    func dismissActionError() {
        actionErrorDismissTask?.cancel()
        actionErrorDismissTask = nil
        actionError = nil
    }

    /// Shared plumbing for the simple task actions: run the client call,
    /// refresh the task list on success, and surface a transient error on
    /// failure.
    private func perform(_ task: ArgusTask, label: String,
                         _ body: (ArgusClient) async throws -> Void) async {
        guard let client else { return }
        do {
            try await body(client)
            Self.log.info("[task] \(label, privacy: .public) \(task.id, privacy: .public) ok")
            await refreshOnce()
        } catch {
            Self.log.error("[task] \(label, privacy: .public) \(task.id, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            showActionError("Failed to \(label) \"\(task.name)\": \(Self.describe(error))")
        }
    }

    private func showActionError(_ message: String) {
        actionError = message
        actionErrorDismissTask?.cancel()
        actionErrorDismissTask = _Concurrency.Task { [weak self] in
            try? await _Concurrency.Task.sleep(for: .seconds(6))
            guard !_Concurrency.Task.isCancelled else { return }
            self?.actionError = nil
        }
    }

    // MARK: - Internals

    private func makeClient() throws -> ArgusClient {
        let baseURL: URL?
        if let raw = preferences.serverURLString, !raw.isEmpty {
            guard let url = URL(string: raw), url.scheme != nil else {
                throw ArgusError.invalidResponse("invalid server URL: \(raw)")
            }
            baseURL = url
        } else {
            baseURL = nil // ArgusConfig falls back to the default local port.
        }
        // Empty token override => resolve from ~/.argus/api-token.
        let tokenOverride = preferences.tokenOverride
        let config = try ArgusConfig.resolve(baseURL: baseURL, token: tokenOverride)
        return ArgusClient(config: config)
    }

    // MARK: - Event stream (live task-list sync)

    /// Kicks the event-stream loop by driving the session's initial open action.
    /// The reconnect path is self-scheduling via ``consumeEvents(since:)`` →
    /// ``applyEventActions(_:)`` (mirrors ``TerminalController``'s pattern).
    private func startEventStream() {
        applyEventActions(eventSession.start())
    }

    /// Opens `/api/events/stream?since=<cursor>` after an optional backoff delay,
    /// then consumes it. Cancel-and-replace so only one attempt is live.
    private func openEventStream(since: Int64, after delay: Duration?) {
        eventStreamTask?.cancel()
        eventStreamTask = _Concurrency.Task { [weak self] in
            if let delay { try? await _Concurrency.Task.sleep(for: delay) }
            if _Concurrency.Task.isCancelled { return }
            await self?.consumeEvents(since: since)
        }
    }

    /// One stream attempt with subscribe-before-snapshot fencing:
    /// 1. Mark this dial in-flight (so a failure re-enters the backoff path).
    /// 2. Open the stream FIRST and buffer decoded events.
    /// 3. Concurrently fetch the `/api/tasks` snapshot; when it lands, apply it
    ///    as the baseline and drain the buffered events on top.
    /// 4. On stream end/failure, schedule a reconnect via the session policy.
    ///
    /// The ordering (stream before snapshot) closes the gap where an event
    /// committed between a snapshot and a later subscribe would be lost — see
    /// `internal/api/events_stream.go` + `gotchas/events.md`.
    private func consumeEvents(since: Int64) async {
        guard let client else { return }
        eventSession.streamOpening()
        eventBuffering = true
        eventBuffer.removeAll()
        eventBufferNeedsResnapshot = false

        // Snapshot runs concurrently on the main actor; it interleaves with the
        // stream loop at each network suspension point (no data race — single
        // actor). When it lands it flips buffering off and drains the buffer.
        let snap = _Concurrency.Task { @MainActor [weak self] in
            guard let self else { return }
            await self.refreshOnce()
            self.flushEventBuffer()
        }

        do {
            for try await item in client.eventsStream(since: since) {
                if _Concurrency.Task.isCancelled { break }
                switch item {
                case .connected:
                    // Response validated before any frame: mark live + reset the
                    // backoff so a quiet events channel isn't stuck reconnecting.
                    eventSession.streamConnected()
                case .event(let raw):
                    applyEventActions(eventSession.handle(raw))
                }
            }
        } catch is CancellationError {
            snap.cancel()
            return
        } catch {
            Self.log.error("[events] stream error: \(String(describing: error), privacy: .public)")
        }
        snap.cancel()
        // If the stream died before the snapshot flipped the flag, don't strand
        // buffered events in limbo — but they're moot on a reconnect resnapshot.
        eventBuffering = false
        if let action = eventSession.streamClosed() {
            Self.log.info("[events] stream closed; reconnecting from cursor=\(self.eventSession.cursor)")
            applyEventActions([action])
        }
    }

    /// Executes the session's actions. Stream open/reconnect schedule the next
    /// attempt; resnapshot and apply are deferred while buffering.
    private func applyEventActions(_ actions: [EventsStreamSession.Action]) {
        for action in actions {
            switch action {
            case .openStream(let since):
                openEventStream(since: since, after: nil)
            case .reconnect(let since, let after):
                openEventStream(since: since, after: after)
            case .resnapshot:
                if eventBuffering {
                    eventBufferNeedsResnapshot = true
                } else {
                    scheduleSnapshot()
                }
            case .apply(let event):
                if eventBuffering {
                    eventBuffer.append(event)
                } else {
                    applyDaemonEvent(event)
                }
            }
        }
    }

    /// Applies the baseline snapshot then drains the buffered events on top (in
    /// id order — last-per-task wins, converging with the snapshot). Buffered
    /// events do NOT notify (they may be historical ring replay); only live
    /// edges do. A resnapshot requested during buffering collapses to one final
    /// snapshot here.
    private func flushEventBuffer() {
        guard eventBuffering else { return }
        eventBuffering = false
        let buffered = eventBuffer
        eventBuffer.removeAll()
        for event in buffered {
            applyDaemonEvent(event, notify: false)
        }
        if eventBufferNeedsResnapshot {
            eventBufferNeedsResnapshot = false
            scheduleSnapshot()
        }
    }

    /// Fires a fresh `/api/tasks` snapshot (resync / created / forked path),
    /// cancel-and-replace so bursts collapse to the latest.
    private func scheduleSnapshot() {
        snapshotTask?.cancel()
        snapshotTask = _Concurrency.Task { [weak self] in await self?.refreshOnce() }
    }

    // MARK: - Incremental event application

    /// Applies one decoded ``DaemonEvent`` to the task list + OS-integration
    /// surfaces. `notify` gates native notifications (false while draining
    /// historical buffered events).
    private func applyDaemonEvent(_ event: DaemonEvent, notify: Bool = true) {
        switch event {
        case .taskRenamed(let id, _, let to):
            patchTask(id: id) { $0.with(name: to) }
        case .taskStatusChanged(let id, _, let to):
            patchTask(id: id) { $0.with(status: to) }
        case .taskCompleted(let id):
            patchTask(id: id) { $0.with(status: TaskStatus.complete.rawValue) }
        case .taskArchived(let id):
            patchTask(id: id) { $0.with(archived: true) }
            clearNeedsInput(id)
            if selectedTaskID == id { selectedTaskID = nil }
        case .taskDeleted(let id):
            tasks.removeAll { $0.id == id }
            pruneTerminalControllers(keeping: Set(tasks.map(\.id)))
            clearNeedsInput(id)
            if selectedTaskID == id { selectedTaskID = nil }
        case .sessionNeedsInput(let id, let needs):
            if needs { addNeedsInput(id, notify: notify) } else { clearNeedsInput(id) }
        case .sessionIdle(let id):
            patchTask(id: id) { $0.with(idle: true) }
            if notify { maybeNotifyIdle(id) }
        case .sessionStarted(let id, _, _):
            // A fresh/resumed session is working, not blocked — clear the flag.
            patchTask(id: id) { $0.with(idle: false) }
            clearNeedsInput(id)
        case .sessionExited(let id, _, _):
            clearNeedsInput(id)
        case .taskContextChanged, .sessionFocus, .messageSent, .messageAcked:
            break // no task-list impact
        case .taskCreated, .taskForked, .resync, .unknown:
            break // resnapshot-class — never delivered as .apply
        }
    }

    /// Replaces a task in-place via a value copy (``ArgusTask`` fields are `let`).
    private func patchTask(id: String, _ transform: (ArgusTask) -> ArgusTask) {
        guard let idx = tasks.firstIndex(where: { $0.id == id }) else { return }
        tasks[idx] = transform(tasks[idx])
    }

    // MARK: - Needs-input tracking (badge / marker / notifications)

    private func addNeedsInput(_ id: String, notify: Bool) {
        patchTask(id: id) { $0.with(needsInput: true) }
        needsInputTaskIDs.insert(id)
        updateBadge()
        guard notify, notifyOnNeedsInput, let task = tasks.first(where: { $0.id == id }) else { return }
        switch needsInputFloodGate.decide(taskID: id, taskName: task.name) {
        case .postIndividual:
            notificationManager.notifyNeedsInput(taskID: id, taskName: task.name)
        case .coalesce(let summary):
            notificationManager.notifyNeedsInputSummary(summary)
        }
    }

    private func clearNeedsInput(_ id: String) {
        patchTask(id: id) { $0.with(needsInput: false) }
        if needsInputTaskIDs.remove(id) != nil { updateBadge() }
        notificationManager.clearNeedsInput(taskID: id)
    }

    private func maybeNotifyIdle(_ id: String) {
        guard notifyOnIdle, !NSApp.isActive,
              let task = tasks.first(where: { $0.id == id }) else { return }
        notificationManager.notifyIdle(taskID: id, taskName: task.name)
    }

    /// Reflects the needs-input count, plus decisions waiting on the user, on the Dock icon.
    private func updateBadge() {
        let count = needsInputTaskIDs.count + pendingDecisionCount
        NSApp.dockTile.badgeLabel = count > 0 ? String(count) : nil
    }

    private func startFallbackPoll() {
        fallbackPollTask = _Concurrency.Task { [weak self] in
            guard let self else { return }
            while !_Concurrency.Task.isCancelled {
                try? await _Concurrency.Task.sleep(for: self.fallbackPollInterval)
                if _Concurrency.Task.isCancelled { break }
                async let config = self.refreshConfig()
                await self.refreshOnce()
                _ = await config
            }
        }
    }

    /// Refreshes the config snapshot on connect, manual reload, and fallback polls.
    /// The daemon marshals its Go `config.Config` with field names verbatim, so
    /// the keys are PascalCase (`Projects`, `Backends`).
    private func refreshConfig() async -> Bool {
        guard let client else { return false }
        let refreshID = UUID()
        configRefreshID = refreshID
        guard let cfg = try? await client.config() else {
            Self.log.debug("[config] warning refresh failed")
            return false
        }
        guard configRefreshID == refreshID, !_Concurrency.Task.isCancelled else { return false }
        let loadError = cfg.configFileError
        if configFileError != loadError {
            Self.log.info("[config] warning visible: \(!loadError.isEmpty)")
            configFileError = loadError
        }
        projectNames = cfg["Projects"]?.objectValue?.keys.sorted() ?? []
        backendNames = cfg["Backends"]?.objectValue?.keys.sorted() ?? []
        if let backend = cfg["Defaults"]?["Backend"]?.stringValue {
            defaultBackendName = backend
        }
        return true
    }

    private func loadConfigNames() async {
        guard let client, await refreshConfig() else { return }
        accounts = (try? await client.accounts()) ?? []
        if let list = try? await client.backends() {
            backendInfos = Dictionary(list.map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        }
    }

    /// Accounts with `isDefault` resolved for `project` (the New Task sheet's
    /// preselection); falls back to the cached global list on failure.
    func accounts(forProject project: String) async -> [Account] {
        guard let client, !project.isEmpty else { return accounts }
        return (try? await client.accounts(project: project)) ?? accounts
    }

    /// Human-readable, token-free rendering of an error for the UI.
    static func describe(_ error: Error) -> String {
        switch error {
        case let ArgusError.transport(msg):
            return "Cannot reach daemon (\(msg))"
        case let ArgusError.http(status, body):
            return "HTTP \(status): \(body)"
        case let ArgusError.decoding(msg):
            return "Bad response: \(msg)"
        case let ArgusError.invalidResponse(msg):
            return msg
        case let ArgusError.tokenUnavailable(path):
            return "No API token at \(path)"
        default:
            return String(describing: error)
        }
    }
}

/// What the Teams rename sheet is renaming.
struct HeraRenameTarget: Identifiable, Equatable {
    let target: HeraTarget
    let currentName: String

    var id: String {
        switch target {
        case .orchestrator(let id): return "orch-\(id)"
        case .role(let id): return "role-\(id)"
        }
    }

    var noun: String {
        if case .orchestrator = target { return "Team" }
        return "Role"
    }
}
