import ArgusKit
import SwiftUI

/// The sidebar's nested Hera-tree mode (`add-mac-hera-rail-toggle`): top-level
/// orchestrators grouped by kanban status, with bridge-nested sub-orchestrators
/// folded under their parent's bridging role — mirroring the TUI rail's
/// nested structure, unlike the retired flat all-orchestrators roster.
///
/// Mounted by ``Sidebar`` in place of the flat task list while
/// ``AppState/sidebarMode`` is `.hera`. Polls `app.heraRoster()` (via
/// ``AppState/refreshHeraRoster()``) on its own ~5s cadence.
struct HeraTreeSidebar: View {
    @Environment(AppState.self) private var app

    @State private var isLoading = true
    @State private var errorMessage: String?

    private static let pollInterval: Duration = .seconds(5)

    private var tree: HeraTree? {
        app.currentHeraRoster.map {
            HeraTreeBuilder.build($0, options: .sidebar(showHidden: app.showHiddenHera))
        }
    }

    var body: some View {
        @Bindable var app = app
        content
            .safeAreaInset(edge: .bottom, spacing: 0) {
                VStack(spacing: 0) {
                    Divider()
                    Toggle("Show hidden", isOn: $app.showHiddenHera)
                        .toggleStyle(.checkbox)
                        .controlSize(.small)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(.bar)
                }
            }
            .task {
                await load()
                while !_Concurrency.Task.isCancelled {
                    try? await _Concurrency.Task.sleep(for: Self.pollInterval)
                    if _Concurrency.Task.isCancelled { break }
                    await load(silent: true)
                }
            }
    }

    @ViewBuilder
    private var content: some View {
        if let errorMessage, tree == nil {
            ContentUnavailableView {
                Label("Couldn't load Hera roster", systemImage: "exclamationmark.triangle")
            } description: {
                Text(errorMessage)
            } actions: {
                Button("Retry") { _Concurrency.Task { await load() } }
            }
        } else if isLoading && tree == nil {
            ProgressView("Loading roster…")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let tree, tree.isEmpty {
            ContentUnavailableView {
                Label("No active orchestrations", systemImage: "point.3.filled.connected.trianglepath.dotted")
            } description: {
                if !app.showHiddenHera { Text("Hidden teams are not shown.") }
            }
        } else if let tree {
            @Bindable var app = app
            List {
                ForEach(tree.sections) { section in
                    Section(Self.sectionTitle(section.status)) {
                        ForEach(section.orchestrators) { node in
                            HeraTreeNodeRow(node: node, foldState: $app.heraFoldState)
                        }
                    }
                }
                if !tree.freelance.isEmpty || !tree.freelanceFinished.isEmpty {
                    Section("Freelance") {
                        ForEach(tree.freelance) { role in
                            HeraTreeRoleRow(role: role)
                        }
                        if !tree.freelanceFinished.isEmpty {
                            HeraFinishedGroup(foldID: HeraFoldState.freelanceFinishedFold,
                                              count: tree.freelanceFinished.count, foldState: $app.heraFoldState) {
                                ForEach(tree.freelanceFinished) { role in
                                    HeraTreeRoleRow(role: role)
                                }
                            }
                        }
                    }
                }
            }
            .listStyle(.sidebar)
        }
    }

    private static func sectionTitle(_ status: String) -> String {
        switch status {
        case "active": return "Active"
        case "backlog": return "Backlog"
        case "blocked": return "Blocked"
        case "done": return "Done"
        default: return status.capitalized
        }
    }

    private func load(silent: Bool = false) async {
        if !silent { isLoading = true }
        do {
            let roster = try await app.refreshHeraRoster()
            if app.selectedHeraRoleID == nil,
               let first = (roster.orchestrators.flatMap(\.roles) + roster.freelance).first(where: \.live) {
                app.selectHeraRole(first.roleID)
            }
            errorMessage = nil
        } catch is CancellationError {
            return
        } catch {
            // Never blank an already-loaded tree on a transient poll failure —
            // only the initial load's error gates the full-screen error view.
            errorMessage = AppState.describe(error)
        }
        isLoading = false
    }
}

/// One row in the tree: recurses via ``DisclosureGroup`` for nodes with
/// children (an orchestrator's roles, or a role's bridged sub-orchestrator),
/// backed by ``HeraFoldState`` rather than SwiftUI's own implicit disclosure
/// state, so fold/expand is an explicit, testable, `AppState`-owned value
/// that survives a roster refresh via the node's stable id.
private struct HeraTreeNodeRow: View {
    let node: HeraTreeNode
    @Binding var foldState: HeraFoldState

    var body: some View {
        if node.children.isEmpty && node.finished.isEmpty {
            rowLabel
        } else {
            DisclosureGroup(isExpanded: isExpandedBinding) {
                ForEach(node.children) { child in
                    HeraTreeNodeRow(node: child, foldState: $foldState)
                }
                if !node.finished.isEmpty, case .orchestrator(let orch) = node.kind {
                    HeraFinishedGroup(foldID: HeraFoldState.finishedFold(orchID: orch.id),
                                      count: node.finished.count, foldState: $foldState) {
                        ForEach(node.finished) { child in
                            HeraTreeNodeRow(node: child, foldState: $foldState)
                        }
                    }
                }
            } label: {
                rowLabel
            }
        }
    }

    private var isExpandedBinding: Binding<Bool> {
        Binding(
            get: { !foldState.isCollapsed(node.id) },
            set: { foldState.setCollapsed(node.id, !$0) }
        )
    }

    @ViewBuilder
    private var rowLabel: some View {
        switch node.kind {
        case .orchestrator(let orch):
            HeraTreeOrchestratorHeader(orch: orch)
        case .role(let role):
            HeraTreeRoleRow(role: role)
        }
    }
}

/// A closed-by-default "N not running" disclosure holding roles that are no longer live.
private struct HeraFinishedGroup<Content: View>: View {
    let foldID: String
    let count: Int
    @Binding var foldState: HeraFoldState
    @ViewBuilder let content: Content

    var body: some View {
        DisclosureGroup(isExpanded: Binding(
            get: { foldState.isOpen(foldID) },
            set: { foldState.setOpen(foldID, $0) }
        )) {
            content
        } label: {
            Text("\(count) not running")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }
}

/// An orchestrator header row: name, pinned/archived markers, and a
/// subtree-needs-input indicator. Non-interactive, matching the TUI rail's
/// plain coordinator headers — only the disclosure triangle toggles fold state.
private struct HeraTreeOrchestratorHeader: View {
    let orch: HeraOrchestrator
    @Environment(AppState.self) private var app

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "point.3.filled.connected.trianglepath.dotted")
                .foregroundStyle(.purple)
            Text(orch.name)
                .fontWeight(.medium)
            if orch.pinned {
                Image(systemName: "pin.fill")
                    .foregroundStyle(.secondary)
                    .font(.caption2)
            }
            if orch.archived {
                Text("hidden")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            if orch.subtreeNeedsInput {
                Image(systemName: "questionmark.circle.fill")
                    .foregroundStyle(.orange)
                    .font(.caption)
                    .help("A role in this orchestrator's subtree needs input")
            }
            Spacer()
            Text("\(orch.roles.count)")
                .foregroundStyle(.secondary)
                .font(.caption)
        }
        .contentShape(Rectangle())
        .opacity(orch.archived ? 0.6 : 1)
        .contextMenu {
            Button(orch.pinned ? "Unpin" : "Pin") {
                _Concurrency.Task { await app.setHeraPinned(orch, pinned: !orch.pinned) }
            }
            Button("Rename\u{2026}") {
                app.renamingHera = HeraRenameTarget(target: .orchestrator(orch.id), currentName: orch.name)
            }
            Button(orch.archived ? "Unhide" : "Hide\u{2026}") {
                if orch.archived {
                    _Concurrency.Task { await app.setHeraArchived(orch, archived: false) }
                } else {
                    app.pendingConfirmation = .archiveOrchestrator(orch)
                }
            }
            Divider()
            if HeraTreeBuilder.acceptsKanbanMove(orch) {
                Menu("Move To") {
                    ForEach(HeraTreeBuilder.canonicalKanbanOrder, id: \.self) { status in
                        Button(status.capitalized) {
                            _Concurrency.Task { await app.setHeraKanban(orch, status: status) }
                        }
                        .disabled(orch.kanbanStatus == status)
                    }
                }
                Divider()
            }
            Button("Nuke Team\u{2026}", role: .destructive) {
                _Concurrency.Task { await app.requestNuke(orch) }
            }
        }
    }
}

/// One role row: kind badge, name, bound-task status (if live), and
/// needs-input / ready-to-close markers. Tapping selects the role via
/// ``AppState/selectHeraRole(_:)`` — a separate selection channel from the
/// flat task list's ``AppState/selectedTaskID``, so switching sidebar modes
/// never disturbs either selection.
private struct HeraTreeRoleRow: View {
    let role: HeraRole

    @Environment(AppState.self) private var app

    private var boundTask: ArgusTask? {
        guard role.live, !role.taskID.isEmpty else { return nil }
        return app.tasks.first { $0.id == role.taskID }
    }

    private var isSelected: Bool {
        app.selectedHeraRoleID == role.roleID
    }

    var body: some View {
        Button {
            app.selectHeraRole(role.roleID)
        } label: {
            HStack(spacing: 8) {
                KindBadge(kind: role.kind)
                Text(role.name)
                    .lineLimit(1)
                if role.live {
                    if let boundTask {
                        TaskStatusIcon(task: boundTask)
                    }
                    Text(role.taskName.isEmpty ? role.taskID : role.taskName)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                } else {
                    Text("unbound")
                        .foregroundStyle(.tertiary)
                        .font(.caption)
                }
                Spacer()
                if role.archived {
                    Text("hidden")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if role.readyToClose {
                    Text("ready")
                        .font(.caption2)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.green.opacity(0.15), in: Capsule())
                        .foregroundStyle(.green)
                }
                if role.boardBlockers > 0 {
                    Label("\(role.boardBlockers)", systemImage: "exclamationmark.triangle.fill")
                        .labelStyle(.titleAndIcon)
                        .font(.caption2.monospacedDigit().bold())
                        .foregroundStyle(.red)
                        .help("\(role.boardBlockers) blocking")
                        .accessibilityElement(children: .ignore)
                        .accessibilityLabel("\(role.boardBlockers) blocking")
                }
                if role.boardUnread > 0 {
                    Text("\(role.boardUnread)")
                        .font(.caption2.monospacedDigit())
                        .padding(.horizontal, 5)
                        .background(Color.accentColor.opacity(0.2), in: Capsule())
                        .help("\(role.boardUnread) unread on its board")
                }
                if let percent = role.contextPercent {
                    Text("\(percent)%")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(percent >= 80 ? Color.orange : Color.secondary)
                        .help("Context used")
                }
                if role.needsInput {
                    Image(systemName: "questionmark.circle.fill")
                        .foregroundStyle(.orange)
                        .help("Needs input")
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .opacity(role.archived ? 0.6 : 1)
        .contextMenu {
            Button("Rename\u{2026}") {
                app.renamingHera = HeraRenameTarget(target: .role(role.roleID), currentName: role.name)
            }
            if role.kind == "worker" {
                Button(role.archived ? "Unhide" : "Hide\u{2026}") {
                    if role.archived {
                        _Concurrency.Task { await app.setHeraArchived(role, archived: false) }
                    } else {
                        app.pendingConfirmation = .hideRole(role)
                    }
                }
            }
            Divider()
            Menu("Set Status") {
                ForEach(HeraTreeBuilder.roleStatusOrder, id: \.self) { status in
                    Button(status.capitalized) {
                        _Concurrency.Task { await app.setHeraRoleStatus(role, status: status) }
                    }
                    .disabled(role.status == status)
                }
            }
            if let boundTask {
                Button("Show in Tasks") { app.selectTask(boundTask.id) }
                Divider()
                TaskActionMenuItems(task: boundTask)
            }
            Divider()
            Button("Nuke Role\u{2026}", role: .destructive) { app.pendingConfirmation = .nukeRole(role) }
        }
        .listRowBackground(isSelected ? Color.accentColor.opacity(0.15) : Color.clear)
    }
}
