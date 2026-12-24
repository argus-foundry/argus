# macos-app Specification

## Purpose

A native macOS SwiftUI application (Conductor-class: sidebar task rail + tabbed
detail pane) that drives the same argus daemon as the TUI and the web PWA,
speaking only the existing REST + SSE API on `:7743`. Ships as a pure SwiftPM
package (`ArgusKit` library + `Argus` executable) with no Xcode project and
no new daemon endpoints.
## Requirements
### Requirement: App shell & task rail

The system SHALL present a sidebar task rail that orders tasks by what needs
the user first: a "Needs you" section, a "Pinned" section, one section per
project (sorted alphabetically, empty project → "(no project)"), and a
collapsed "Archived" section last. Each task SHALL appear in exactly one
section. Within a section tasks SHALL sort by attention state (needs you,
failed, working, idle, pending, in review, done) and then newest first.
Inside a project section, in-review and done tasks SHALL fold under their own
collapsed disclosures. Each row SHALL show an attention glyph, the task name,
a secondary line (branch and elapsed time; plus project outside a project
section; the failure reason for a failed task), and PR, pin and Hera-managed
markers. The detail pane SHALL offer Terminal, Changes, Files, Info and
Messages tabs for the selected task.

#### Scenario: Attention-first grouping

- **WHEN** the app loads the task list from `GET /api/tasks`
- **THEN** tasks waiting on the user are listed under "Needs you", pinned
  tasks under "Pinned", every other non-archived task under its project, and
  archived tasks under a collapsed "Archived" section, with no task listed
  twice

#### Scenario: Finished work folds away

- **WHEN** a project section contains in-review or done tasks
- **THEN** they are hidden under "In review" and "Done" disclosures showing
  their counts until the user opens them, and the open/closed state of every
  section and disclosure persists across launches

#### Scenario: Needs-input surfaces in the rail

- **WHEN** a task's live session is idle-gated into needs-input (per the
  daemon's existing idle detector, reflected in the task list response or a
  `session.needs_input` event)
- **THEN** the task moves to the "Needs you" section without requiring the
  user to open the detail pane

#### Scenario: Detail tabs switch without losing terminal state

- **WHEN** the user switches from the Terminal tab to the Changes tab and back
- **THEN** the terminal view's scrollback and live connection are preserved
  (no PTY stream reconnect on tab switch)

#### Scenario: Selection survives a task leaving the list

- **WHEN** the selected task is archived or deleted
- **THEN** the selection moves to the adjacent visible row instead of
  leaving the detail pane empty

### Requirement: Live terminal streaming

The system SHALL render a task's live PTY output by reading `GET
/api/tasks/{id}/output` for the `X-Output-Total` resume offset, then opening
`GET /api/tasks/{id}/stream` (SSE, base64-encoded frames) with `?since=` set
to that offset so replay has no gap and no overlap; it SHALL send keystrokes
via `POST /api/tasks/{id}/input`, propagate terminal resizes via `POST
/api/tasks/{id}/resize`, handle SSE `exit` events (carrying a `rerendering`
flag) and `clipboard` events, and reconnect the stream with exponential
backoff on drop.

#### Scenario: Resume with no gap or overlap

- **WHEN** the terminal view opens for a task with existing output
- **THEN** the app reads `X-Output-Total` from `/output`, opens `/stream`
  with `?since=<that value>`, and the rendered scrollback contains every byte
  exactly once — no duplicated frame, no missing frame

#### Scenario: Exit event triggers rerender, not disconnect

- **WHEN** the SSE stream emits an `exit` event with `rerendering: true`
- **THEN** the terminal view keeps the connection semantics consistent with a
  restart in place (re-renders from the daemon's replay) rather than treating
  it as a terminal failure requiring a user-visible error

#### Scenario: Stream drop reconnects with backoff

- **WHEN** the SSE connection drops (network blip, daemon bounce)
- **THEN** the app retries with exponential backoff and resumes from the
  last-seen offset via `?since=`, without duplicating already-rendered output

### Requirement: Task lifecycle over REST

The system SHALL support creating a task (project, backend, prompt, optional
name via `POST /api/tasks`), and stopping, restarting, resuming, archiving,
unarchiving, renaming, deleting, and forking an existing task via their
respective `/api/tasks/{id}/*` endpoints, with a confirmation prompt before
any destructive action (stop, delete).

#### Scenario: Create task with optional name

- **WHEN** the user submits the new-task form with project, backend, and
  prompt but no name
- **THEN** `POST /api/tasks` is called without a `name` field and the daemon's
  existing auto-naming applies; when a name is provided it is sent verbatim

#### Scenario: Destructive actions require confirmation

- **WHEN** the user chooses Stop or Delete on a task
- **THEN** the app shows a native confirmation dialog before issuing the
  corresponding `POST /api/tasks/{id}/stop` or `DELETE /api/tasks/{id}`
  request; a cancelled dialog issues no request

### Requirement: Git surfaces

The system SHALL provide a unified-diff viewer (`GET
/api/tasks/{id}/git/diff`), a git status view (`GET /api/tasks/{id}/git/status`),
a worktree file tree (`GET /api/tasks/{id}/files`), and PR/branch links per
task (`GET /api/tasks/{id}/links`).

#### Scenario: Diff view renders unified diff

- **WHEN** the user opens the Diff tab for a task with uncommitted changes
- **THEN** the app fetches `GET /api/tasks/{id}/git/diff` and renders the
  unified diff with added/removed line styling

#### Scenario: PR link surfaces from links endpoint

- **WHEN** a task has an open PR recorded by the daemon
- **THEN** `GET /api/tasks/{id}/links` supplies the PR URL and the Info tab
  renders it as a clickable link

### Requirement: Events integration

The system SHALL consume `GET /api/events/stream` (named SSE events, resumed
from a since-cursor, with resync handling on cursor-invalid responses) to
drive live task-list updates without polling, and — subject to the user's
notification preferences in Settings — SHALL raise a native macOS
notification plus increment a dock badge count when a `session.needs_input`
event names a task that is not currently focused in the UI, and SHALL raise a
native macOS notification when a `session.idle` event names a task that is
not currently focused in the UI. The needs-input notification preference
SHALL default to enabled (opt-out). The idle notification preference SHALL
default to disabled (opt-in) — idle events fire far more often than
needs-input across a fleet of concurrently-running tasks, so an enabled-by-
default idle notification floods the user; anyone who wants idle banners can
still turn them on in Settings.

To avoid flooding the user with one notification per task during a burst of
real needs-input transitions (e.g. catching up on an SSE reconnect backlog,
or several tasks legitimately hitting needs-input around the same time), the
system SHALL apply a client-side burst policy to needs-input notifications
specifically: while arrivals for distinct tasks stay under a small threshold
within a short rolling window, each posts its own notification immediately;
once that threshold is exceeded, further arrivals within the same burst
SHALL be coalesced into a single, updating summary notification instead of
one notification per task. This burst policy is layered on top of (and does
not replace) the existing per-task dedupe that prevents restacking a second
notification for a task that already has one pending.

#### Scenario: Task list updates without polling

- **WHEN** a task transitions status on the daemon (e.g. `in_progress` →
  `in_review`)
- **THEN** the events stream delivers the corresponding named event and the
  rail re-sorts/re-labels the task without the app issuing a fresh
  `GET /api/tasks` poll

#### Scenario: Needs-input raises a notification when unfocused

- **WHEN** a `session.needs_input` event names a task that is not the
  currently-selected task in the app
- **THEN** the app raises a native macOS notification and increments the dock
  badge count; no notification fires if that task is already focused

#### Scenario: Idle notifications are off by default

- **WHEN** the user has never changed the idle-notification setting in
  Settings
- **THEN** a `session.idle` event naming an unfocused task raises no native
  macOS notification

#### Scenario: Idle notifications fire once explicitly enabled

- **WHEN** the user turns on the idle-notification toggle in Settings
- **THEN** a subsequent `session.idle` event naming a task that is not
  currently focused in the UI raises a native macOS notification

#### Scenario: Resync on invalid cursor

- **WHEN** the events stream reports the client's since-cursor is no longer
  valid (evicted from the daemon's ring)
- **THEN** the app performs a full `GET /api/tasks` resync and resumes the
  events stream from the daemon's current cursor

#### Scenario: Sparse needs-input arrivals each post individually

- **WHEN** needs-input events for different tasks arrive spaced apart such
  that the burst threshold is never exceeded within the rolling window
- **THEN** each task's own native notification posts individually and
  immediately, with no added delay

#### Scenario: A burst of needs-input arrivals coalesces into one summary

- **WHEN** needs-input events for more distinct tasks than the burst
  threshold arrive within the rolling window (e.g. catching up on an SSE
  reconnect backlog)
- **THEN** the arrivals up to the threshold post their own notifications as
  usual, and every arrival beyond the threshold is coalesced into a single
  summary notification naming/counting the affected tasks instead of posting
  one notification each

### Requirement: Schedules and settings

The system SHALL list schedules and support running one immediately via
`GET /api/schedules` and `POST /api/schedules/{id}/run`, and SHALL provide a
settings surface for the server URL and auth token, defaulting to
`http://localhost:7743` and the token at `~/.argus/api-token`.

#### Scenario: Run-now triggers immediate execution

- **WHEN** the user selects "Run now" on a schedule row
- **THEN** the app issues `POST /api/schedules/{id}/run` and reflects the
  resulting task appearing in the rail

#### Scenario: Settings default to local daemon

- **WHEN** the app launches with no prior settings configured
- **THEN** it connects to `http://localhost:7743` using the token read from
  `~/.argus/api-token`, and the settings surface lets the user override either
  value for a remote daemon

### Requirement: Build & run without Xcode

The system SHALL build and test as a pure SwiftPM package (`swift build`,
`swift test`, wired to `make mac-build` / `make mac-test`), SHALL run
directly via `make mac-run`, and SHALL assemble a runnable, ad-hoc-codesigned
`.app` bundle via `make mac-app` — with no `.xcodeproj` or `.xcworkspace`
checked into the repo.

#### Scenario: Make targets build without Xcode project files

- **WHEN** `make mac-build` runs in an environment with only the Swift
  toolchain (no Xcode project generation step)
- **THEN** the build succeeds via `swift build --package-path macos` and
  produces the `Argus` executable

#### Scenario: mac-app produces a launchable bundle

- **WHEN** `make mac-app` runs after a successful `mac-build`
- **THEN** it assembles `Argus.app` with an ad-hoc code signature and the
  bundle launches from Finder or `open` without a Gatekeeper "unidentified
  developer" prompt requiring override

### Requirement: App branding

The system SHALL present the Argus shield/eye mark as the app's icon in the
Dock, Finder, and Cmd+Tab switcher, both for the packaged `.app` bundle (via
`Info.plist`'s `CFBundleIconFile`) and for the bare `swift run` executable
(via `NSApplication.shared.applicationIconImage`, set at launch from a
resource bundled with the SwiftPM target) — no user-visible surface SHALL
fall back to AppKit's generic executable icon.

#### Scenario: Packaged bundle carries the icon

- **WHEN** `make mac-app` assembles `Argus.app`
- **THEN** `Contents/Resources/AppIcon.icns` exists and `Info.plist`
  declares it via `CFBundleIconFile`, so Finder and the Dock show the Argus
  mark without launching the app

#### Scenario: Bare executable also shows the icon

- **WHEN** the app is launched via `swift run Argus` (no `.app` bundle)
- **THEN** the Dock icon shows the Argus mark rather than AppKit's generic
  fallback, because `AppDelegate.applicationDidFinishLaunching` sets
  `NSApplication.shared.applicationIconImage` from the bundled resource

### Requirement: Three-surface frontend parity policy

CLAUDE.md SHALL document a parity rule: any user-facing feature change must be
evaluated against all three frontends (TUI, web app, macOS app), where parity
is scoped to the REST-exposed surface, and any intentional gap between
frontends SHALL be recorded as an explicit named follow-up rather than left
undocumented.

#### Scenario: New REST-exposed feature triggers a parity check

- **WHEN** a change adds a new REST-exposed, user-facing capability (e.g. a
  new task action)
- **THEN** the change's proposal notes whether the TUI, web app, and macOS app
  each adopt it, and any frontend that does not gets an explicit follow-up
  reference rather than silent omission

#### Scenario: Non-REST capability is exempt

- **WHEN** a change is TUI-only by nature (e.g. a keybinding rebind) with no
  REST-exposed surface
- **THEN** the parity rule does not require web or macOS app changes, since
  parity is scoped to the REST-exposed surface only

### Requirement: Terminal input Ctrl+Z guard

The system SHALL remove the Ctrl+Z byte (`0x1A`, ASCII SUB) from all keyboard
input captured in the terminal surface before forwarding it to the daemon's
`POST /api/tasks/{id}/input` endpoint. All other bytes — including other control
characters such as Ctrl+C (`0x03`), Ctrl+Y (`0x19`), and ESC (`0x1B`) — SHALL be
forwarded unchanged and in their original order.

A literal Ctrl+Z keypress SHALL be swallowed (nothing is forwarded); the app
SHALL NOT remap Ctrl+Z to another action, because the SwiftUI surface has no
terminal pane-zoom / fullscreen affordance analogous to the TUI's Ctrl+Z remap.

This guard exists because Claude Code's CLI runs its own background-session
supervisor: a literal Ctrl+Z byte reaching it reparents the agent session out of
argus's process tree permanently, orphaning it. The TUI already guards the same
footgun by never forwarding Ctrl+Z to the PTY; this requirement establishes
parity for the macOS app.

The decision logic SHALL be a pure, dependency-free helper
(`ArgusKit.TerminalInput.sanitize`) so it is unit-testable without SwiftTerm or
AppKit, and the terminal input delegate (`Argus.TerminalCoordinator.send`)
SHALL call it at the single outbound chokepoint and SHALL log when a byte is
dropped.

#### Scenario: A lone Ctrl+Z keypress is swallowed

- **WHEN** the user presses Ctrl+Z while the terminal has focus and SwiftTerm
  delivers a `0x1A` byte to the input delegate
- **THEN** no bytes are forwarded to `POST /input` (the keystroke is dropped) and
  the agent session is neither suspended nor reparented out of argus's process
  tree

#### Scenario: Ctrl+Z embedded in a payload is stripped, the rest forwarded

- **WHEN** an outbound input payload contains a `0x1A` byte among other bytes
- **THEN** the `0x1A` byte(s) are removed and the remaining bytes are forwarded
  to `POST /input` unchanged and in their original order

#### Scenario: Other control bytes reach the PTY untouched

- **WHEN** the user presses a control key other than Ctrl+Z (e.g. Ctrl+C `0x03`,
  Ctrl+Y `0x19`, or ESC `0x1B`)
- **THEN** the corresponding byte is forwarded to `POST /input` unchanged — the
  guard is surgical to Ctrl+Z, not a blanket control-byte filter

### Requirement: Hera tree sidebar mode

The system SHALL provide a toggle that switches the sidebar between the flat task list (grouped by project, as today) and a nested Hera tree, sourced from `GET /api/hera`. Top-level orchestrators SHALL be grouped by `kanban_status`. An orchestrator whose `bridge_parent_orch_id` is set SHALL render nested under that parent's bridging role, not as a separate top-level entry. Fold/expand state for tree nodes SHALL be maintained locally in the app's view state and SHALL NOT be persisted server-side or synced across clients.

#### Scenario: Toggle switches sidebar mode

- **WHEN** the user activates the sidebar's mode toggle
- **THEN** the sidebar's content switches between the flat project-grouped task list and the nested Hera tree, without affecting the currently selected task/role binding unless that task no longer exists in the new mode's data

#### Scenario: Top-level orchestrators group by kanban status

- **WHEN** the Hera tree is displayed
- **THEN** top-level orchestrators (those with a null `bridge_parent_orch_id`) are grouped into sections by their `kanban_status` value

#### Scenario: A nested orchestrator renders under its bridge parent

- **WHEN** an orchestrator's `bridge_parent_orch_id` identifies another orchestrator
- **THEN** it renders nested beneath that parent orchestrator's bridging role, and does not also appear as a separate top-level or kanban-grouped entry

#### Scenario: Fold state survives a refresh poll

- **WHEN** the user collapses a tree node and the sidebar's periodic data refresh completes
- **THEN** that node remains collapsed, without the app persisting the fold state to the daemon

### Requirement: Hera dual-pane detail view

The system SHALL show a dual-pane detail view when the sidebar is in Hera mode and a role is selected: one pane bound to the active orchestrator's own coordinator task, the other bound to the selected role's task — except when the selected role is itself a coordinator, in which case that role's pane SHALL show a read-only roster-list details region (the same role data the flat roster previously rendered) instead of a live terminal. This view SHALL replace the single-task `DetailView` only while the sidebar is in Hera mode; `DetailView`'s existing behavior in the flat task-list mode SHALL be unchanged. This requirement covers read-only navigation only — no Hera mutation (spawning a worker, sending a message, editing a plan node) SHALL be exposed anywhere in this view, matching the existing TUI-only mutation scope.

#### Scenario: Selecting a worker or freelance role shows two live panes

- **WHEN** the user selects a worker or freelance role in the Hera tree
- **THEN** the detail area shows two panes side by side: the active orchestrator's coordinator pane, and the selected role's own live pane

#### Scenario: Selecting a coordinator shows a roster region instead of a terminal

- **WHEN** the user selects a role whose `kind` is `coordinator`
- **THEN** the corresponding pane shows a read-only roster list for that coordinator's orchestrator instead of a live terminal

#### Scenario: Flat task-list mode is unaffected

- **WHEN** the sidebar is in flat task-list mode
- **THEN** selecting a task shows the existing single-task `DetailView` (Terminal/Diff/Files/Info tabs) exactly as before this change

#### Scenario: No spawn, messaging or plan controls are present

- **WHEN** the user views either pane of the dual-pane detail view, including the roster-list details region
- **THEN** no control is presented that would spawn a worker, send a hera message, or mutate a plan node (the REST-reachable mutations live in the Teams sidebar's context menus — see "Hera team mutations")

### Requirement: Global keyboard shortcuts and overflow actions

The system SHALL provide keyboard shortcuts for switching the active detail tab, opening a shortcuts-help sheet, and triggering the existing destroy, fork, open-repo, and open-PR actions, and SHALL provide a keyboard shortcut that selects the next task whose session needs input. The system SHALL add a "Prune stale worktrees" item to the toolbar overflow menu that triggers the existing prune action.

#### Scenario: Switch tabs via shortcut

- **WHEN** the user presses the tab-switch shortcut for a given tab index
- **THEN** the detail pane's active tab changes to the corresponding tab (Terminal/Diff/Files/Info)

#### Scenario: Open shortcuts help via shortcut

- **WHEN** the user presses the help shortcut
- **THEN** a sheet listing the app's keyboard shortcuts is presented

#### Scenario: Trigger destroy via shortcut

- **WHEN** the user presses the destroy shortcut with a task selected
- **THEN** the same confirmation dialog used by the existing mouse-driven destroy action is shown before any destructive request is issued

#### Scenario: Trigger fork via shortcut

- **WHEN** the user presses the fork shortcut with a task selected
- **THEN** the existing fork action is triggered identically to its mouse-driven equivalent

#### Scenario: Open repo via shortcut

- **WHEN** the user presses the open-repo shortcut with a task selected
- **THEN** the task's worktree opens in Finder/editor identically to its mouse-driven equivalent

#### Scenario: Open PR via shortcut from either context

- **WHEN** the user presses the open-PR shortcut, whether the app's global scope or the agent/terminal view is focused
- **THEN** the task's PR opens in the browser identically to its mouse-driven equivalent

#### Scenario: Jump to next needs-input task via shortcut

- **WHEN** the user presses the jump-to-needs-input shortcut
- **THEN** the rail selection moves to the next task whose session needs input, matching the TUI's jump behavior

#### Scenario: Prune stale worktrees from overflow menu

- **WHEN** the user selects "Prune Completed Tasks" from the Argus menu or the command palette and confirms
- **THEN** the existing prune action runs identically to how it runs from the TUI

### Requirement: Task rail quick actions

The system SHALL show status-advance and status-revert as right-click context-menu items on a task rail row, and SHALL provide keyboard shortcuts for the existing archive action and a new pin action.

#### Scenario: Status advance/revert via context menu

- **WHEN** the user right-clicks a task row
- **THEN** the context menu includes status-advance and status-revert items that perform the same transition as the TUI's `s`/`S` keys

#### Scenario: Archive via shortcut

- **WHEN** the user presses the archive shortcut with a task selected
- **THEN** the existing archive action is triggered identically to its mouse-driven equivalent

#### Scenario: Pin via shortcut

- **WHEN** the user presses the pin shortcut with a task selected
- **THEN** the task is pinned/unpinned via `POST /api/tasks/{id}/pin`, and its pinned state is read from the `pinned` field of `GET /api/tasks` (never a per-row fetch)

### Requirement: Task rail filter access

The system SHALL provide a keyboard shortcut that focuses the sidebar's filter field, and SHALL provide a persistent toggle in the sidebar's options menu for showing or hiding hera-managed tasks. The filter SHALL match task name, project and branch.

#### Scenario: Focus filter field via shortcut

- **WHEN** the user presses the filter shortcut
- **THEN** keyboard focus moves to the sidebar's filter text field

#### Scenario: Toggle hera-managed visibility via persistent control

- **WHEN** the user changes "Show Hera-managed tasks" in the sidebar's options menu
- **THEN** hera-managed tasks are shown or hidden in the rail accordingly, the choice persists across launches, and the options button renders filled while they are hidden

### Requirement: Terminal view keyboard shortcuts

The system SHALL intercept a fixed allowlist of Cmd- and Shift-modified key chords in the Terminal tab — Cmd+Up/Down (previous/next task), Cmd+Left/Right (detail-tab cycling — no split-pane view exists in the mac app; this is the resolved analog to the TUI's pane-focus chord), Shift+Up/Down/PageUp/PageDown/End (scrollback), and a copy-visible-output shortcut — before they reach the terminal surface, and SHALL forward every other keystroke to `POST /api/tasks/{id}/input` unchanged, identically to current behavior.

#### Scenario: Switch tasks via Cmd+Up/Down without PTY leak

- **WHEN** the terminal has focus and the user presses Cmd+Up or Cmd+Down
- **THEN** the rail selection moves to the previous/next task and no bytes for that keystroke are sent to `POST /input`

#### Scenario: Cycle the detail tab via Cmd+Left/Right without PTY leak

- **WHEN** the terminal has focus and the user presses Cmd+Left or Cmd+Right
- **THEN** the active detail tab (Terminal/Diff/Files/Info) cycles to the previous/next tab and no bytes for that keystroke are sent to `POST /input`

#### Scenario: Scroll via Shift chords without PTY leak

- **WHEN** the terminal has focus and the user presses Shift+Up, Shift+Down, Shift+PageUp, Shift+PageDown, or Shift+End
- **THEN** the terminal's scrollback position changes accordingly and no bytes for that keystroke are sent to `POST /input`

#### Scenario: Copy visible output via shortcut

- **WHEN** the terminal has focus and the user presses the copy-output shortcut
- **THEN** the terminal's currently visible output is copied to the system clipboard

#### Scenario: Unclaimed keystrokes still reach the PTY unchanged

- **WHEN** the terminal has focus and the user presses any key not in the intercepted allowlist
- **THEN** the corresponding bytes are forwarded to `POST /input` unchanged, exactly as before this change

### Requirement: Claude session switcher

The system SHALL provide a toolbar button in the Terminal tab that opens a picker sheet listing the current task's available Claude sessions, mirroring the TUI's session-switch action.

#### Scenario: Open session picker and switch sessions

- **WHEN** the user selects the session-switcher toolbar button and chooses a session from the picker sheet
- **THEN** the terminal view attaches to the selected Claude session for that task

### Requirement: macOS terminal keeps the user's place and draft across a resize kick

The macOS terminal SHALL send `scrolled_up` (SwiftTerm viewport above the bottom) and `composer_dirty` (the same typed-since-submit fold as the TUI and web, computed by a pure ArgusKit function over input actually sent to the agent, after Ctrl+Z sanitizing) with each resize, and SHALL surface the response's `deferred` value. While deferred it SHALL re-send the current size when scrolled back to the bottom and every 10 seconds, and SHALL stop when the deferral clears, a kick lands, or the terminal view is dismissed or its task changes.

#### Scenario: Scrolled up while the window resizes

- **WHEN** the pane is scrolled up and the window is resized past the margin
- **THEN** the daemon defers the kick and the client retries until the pane is at the bottom

#### Scenario: Typed fold

- **WHEN** input is sent as "fix" then Enter
- **THEN** the flag is set after "fix" and cleared after Enter

#### Scenario: View dismissed

- **WHEN** the terminal view is dismissed while a retry is pending
- **THEN** no further resize request is made

### Requirement: Attention state filter

The system SHALL show one filter chip per attention state that currently has
tasks, each with its count, above the task rail, and SHALL show the same
counts in the window's status bar.

#### Scenario: Filter by state

- **WHEN** the user activates one or more state chips
- **THEN** the rail shows only tasks in those states, with every section and disclosure opened so no match is hidden

#### Scenario: Status bar count filters the rail

- **WHEN** the user clicks a count in the status bar
- **THEN** the rail filters to that state alone, and clicking it again clears the filter

### Requirement: Task switcher and command palette

The system SHALL provide a task switcher (Cmd+J) and a command palette
(Cmd+K) as one keyboard-driven overlay with fuzzy matching. The palette and
the menu bar SHALL be generated from a single action list so neither can
offer a command the other lacks.

#### Scenario: Jump to a task

- **WHEN** the user opens the task switcher
- **THEN** every task is listed with tasks needing the user first, typing narrows by name, project and branch, and Return selects the highlighted task, revealing its sidebar row and showing its terminal

#### Scenario: Start a task from the switcher

- **WHEN** the user has typed text in the task switcher
- **THEN** a final "New task" row opens the New Task sheet with that text as the prompt

#### Scenario: Run a command

- **WHEN** the user opens the command palette, or types `>` in the task switcher
- **THEN** every currently-enabled command is listed with its shortcut, and Return runs the highlighted one

### Requirement: Menu bar commands

The system SHALL expose every task, navigation and view command as a menu-bar
item carrying its keyboard shortcut, disabled when it does not apply to the
current selection. Shortcuts SHALL NOT be implemented as hidden buttons.

#### Scenario: Shortcut fires with the terminal focused

- **WHEN** the terminal has keyboard focus and the user presses a menu-bar shortcut
- **THEN** the command runs and no byte is sent to the agent's PTY

### Requirement: Split detail view

The system SHALL let the user keep the live terminal visible beside any other
detail tab.

#### Scenario: Toggle split

- **WHEN** the user toggles split view (Cmd+\ or the header button)
- **THEN** the terminal occupies the left pane and the most recent non-terminal tab the right pane, selecting another tab replaces only the right pane, and the setting persists across launches

### Requirement: Task header actions

The system SHALL show, in the detail header, the task's attention state and
the lifecycle actions that apply to it: Stop while a session is live, Resume
when none is, and Archive or Unarchive for in-review and done tasks.

#### Scenario: Header reflects session liveness

- **WHEN** the selected task's `live` field is true
- **THEN** the header offers Stop (confirmed before it runs) and does not offer Resume

### Requirement: Terminal stays readable while connecting

The system SHALL NOT cover terminal output that has already painted while a
stream is connecting or reconnecting.

#### Scenario: Connect after the snapshot painted

- **WHEN** the output snapshot has painted and the live stream is not yet open
- **THEN** the terminal stays fully visible with a small non-blocking "Connecting" indicator, and the blocking overlay is used only before any output has painted

### Requirement: Usage readout

The system SHALL show the daemon's cached account usage from `GET /api/usage`
in the status bar: five-hour and weekly percentages per Claude account with a
reading, and the weekly percentage for Codex.

#### Scenario: Account without a reading

- **WHEN** an account has no cached reading
- **THEN** no meter is shown for it

### Requirement: Task messages tab

The system SHALL show a read-only Messages tab listing the selected task's
Hera messages (`GET /api/tasks/{id}/hera-messages`) and task inbox
(`GET /api/tasks/{id}/inbox`), newest first.

#### Scenario: Viewing never acknowledges

- **WHEN** the user opens or scrolls the Messages tab
- **THEN** no message is marked read or acknowledged on the daemon

### Requirement: Discard a changed file

The system SHALL let the user discard one file's changes from the Changes tab
via `POST /api/tasks/{id}/git/discard`, after confirmation.

#### Scenario: Discard and reload

- **WHEN** the user confirms discarding a file
- **THEN** the file is restored (an untracked file is deleted) and the Changes tab reloads

### Requirement: Hera team mutations

The system SHALL offer the REST-reachable Hera mutations from context menus
in the Teams sidebar: moving a top-level team between kanban statuses, setting
a role's status, nuking a role, and nuking a team.

#### Scenario: Move a team

- **WHEN** the user picks a kanban status for a top-level team
- **THEN** the app calls `POST /api/hera/orchestrators/{id}/kanban` and the tree regroups; the item is not offered for a nested team

#### Scenario: Nuke shows what it will remove

- **WHEN** the user chooses to nuke a team
- **THEN** the app fetches `GET /api/hera/orchestrators/{id}/nuke-preview` and the confirmation states the team, agent and worktree counts before anything is removed

### Requirement: Layout snapshot hook

The system SHALL, when launched with `ARGUS_MAC_SNAPSHOT=<path>`, render its
main window to a PNG at that path after a delay and quit.

#### Scenario: Snapshot without screen capture permission

- **WHEN** the app binary is run directly with `ARGUS_MAC_SNAPSHOT` set
- **THEN** a PNG of the window content is written and the process exits

### Requirement: Hide, pin and rename teams and roles

The system SHALL let the user hide (archive), unhide, pin, unpin and rename a team, and hide, unhide and rename a worker role, from the Teams sidebar context menus and the Team menu, matching the web app. Hiding a team or a role's live session SHALL require confirmation.

#### Scenario: Hide a worker role

- **WHEN** the user confirms hiding a worker role
- **THEN** the app calls `POST /api/hera/roles/{id}/archive`, the row leaves the Teams list, and its live session is stopped by the daemon while the worktree is kept

#### Scenario: Rename a team

- **WHEN** the user renames a team to a new non-empty name of at most 100 characters
- **THEN** the app calls `POST /api/hera/orchestrators/{id}/rename` and the tree shows the new name; a name already in use is reported in the action banner

#### Scenario: Non-worker roles cannot be hidden

- **WHEN** the selected role is a coordinator or freelance role
- **THEN** Hide Role is disabled and the context menu does not offer it

### Requirement: Show hidden teams toggle

The system SHALL keep archived teams and roles out of the Teams sidebar by default and SHALL offer a "Show hidden" toggle, also available as a Team menu command, that lists them dimmed and marked hidden.

#### Scenario: Hidden rows are off by default

- **WHEN** the Teams sidebar loads and a team or role is archived
- **THEN** that team or role is not listed

#### Scenario: Reveal and restore

- **WHEN** the user turns on Show hidden and chooses Unhide on a hidden row
- **THEN** the app calls the matching `unarchive` endpoint and the row is shown normally

### Requirement: Finished roles fold away

The system SHALL list under each team only the roles that have a live session, need input, or have unread board items, and SHALL fold the remaining roles under a closed "N finished" disclosure for that team; freelance roles are folded the same way. A role stays in the main list while any role in a team bridged beneath it is still ongoing.

#### Scenario: Dead roles are folded

- **WHEN** a team has two live roles and three unbound roles with nothing unread
- **THEN** the team lists the two live roles and shows "3 not running", closed

#### Scenario: A role that wants the user is never folded

- **WHEN** an unbound role has unread board items or needs input
- **THEN** it appears in the team's main list

### Requirement: Diff line tints span the pane

The system SHALL paint added and removed line backgrounds across the full width of the Changes pane for short lines, while long lines remain horizontally scrollable.

#### Scenario: Short added line

- **WHEN** a file's diff contains a short added line
- **THEN** the green background extends to the right edge of the diff pane

#### Scenario: Long line

- **WHEN** a diff line is wider than the pane
- **THEN** the diff scrolls horizontally and the tint covers the whole line

### Requirement: Async actions are logged

The system SHALL log the outcome of each daemon-facing action (usage poll, task actions including pin, stop-all, prune, discard, fork, Hera kanban, role status, hide, pin, rename and nuke) with `os.Logger`, recording success and failure.

#### Scenario: Failed action

- **WHEN** a daemon request for one of these actions fails
- **THEN** an error line naming the action and the error is logged and the failure is shown in the action banner

### Requirement: Coordinator board

The system SHALL show a Board section beneath the team roster when a coordinator role is selected in the Teams sidebar, listing that coordinator's open board items (decisions, FYIs, actions and todos) from `GET /api/hera/roles/{id}/board` in board order: blocking actions first, then decisions, FYIs and ready actions, then pending-trigger items and todos, by ascending id within each band. Unread items SHALL be marked, deferred items SHALL be hidden unless "Show deferred" is on, and the board SHALL refresh on the app's five-second Hera cadence only while it is on screen.

#### Scenario: Board lists a coordinator's items

- **WHEN** the user selects a coordinator whose board has one unread decision and one read FYI
- **THEN** the Board section lists the decision first with an unread marker and the FYI after it without one

#### Scenario: Deferred items are hidden by default

- **WHEN** the board has a deferred item and "Show deferred" is off
- **THEN** the item is not listed and the empty state says how many deferred items are hidden

### Requirement: Read a board item in full

The system SHALL expand a board item in place to show its full body, trigger and command, with a Copy button for the command, and SHALL mark an unread item read with its `updated_at` revision when it is opened. Links in the body SHALL open only when they use `http` or `https`.

#### Scenario: Opening an unread item marks it read

- **WHEN** the user expands an unread FYI
- **THEN** the full text is shown and the app sends `PUT .../read-state` with `read: true` and the item's `updated_at`

### Requirement: Answer a decision

The system SHALL let the user answer an open decision by picking one of its options, choosing "Something else" with a non-blank note, or sending a comment-only note that leaves the decision open, with notes capped at 4 KiB. Each answer SHALL be sent to `POST .../board/answers` with a client-generated action id and the item's `updated_at`, frozen before the first send; while the outcome is unknown the answer stays locked and Retry resends exactly the same payload. An answer counts as landed only when the result echoes the same item and action id with `resolved` (or `commented` for a comment). Resident approvals SHALL NOT be answerable from the board.

#### Scenario: Picking an option resolves the decision

- **WHEN** the user picks an option and submits, and the daemon returns `resolved` for that item and action id
- **THEN** the item shows "Answer sent" and the draft is cleared

#### Scenario: A lost response is retried verbatim

- **WHEN** the answers request fails with a network error or a server error
- **THEN** the draft stays locked and Retry resends the same action id, choice, note and revision

#### Scenario: The item changed before the answer landed

- **WHEN** the daemon returns `conflict` with a fresh copy of the item
- **THEN** the app shows the fresh item, keeps the user's note, clears the chosen option and asks the user to choose again

#### Scenario: The item was closed elsewhere

- **WHEN** the daemon reports the item already resolved or missing
- **THEN** the app shows that the response was not saved, keeps the note available to copy, and offers Discard

### Requirement: Polls never overwrite an answer in progress

The system SHALL keep the copy of an item the user is answering when a board refresh brings a newer revision, and SHALL instead show that the item changed with a Show Latest control that loads the new copy while keeping the note. Items that leave the board while they hold a draft or an unconfirmed answer SHALL stay listed.

#### Scenario: Newer revision arrives mid-answer

- **WHEN** the user has typed a note on a decision and a refresh returns that decision with a new `updated_at`
- **THEN** the note and the item text the user was reading stay in place and a "This item changed" notice offers Show Latest

### Requirement: Mark read, defer and dismiss board items

The system SHALL offer Mark as Read/Unread, Defer/Restore and Dismiss for each open board item from its context menu and its expanded footer, each sending the item's `updated_at` as `expected_updated_at`. Dismiss SHALL go through the app's confirmation dialog. A revision conflict, already-resolved or missing response SHALL reload the board and say the item changed.

#### Scenario: Dismiss asks first

- **WHEN** the user chooses Dismiss on a decision
- **THEN** a confirmation dialog appears and the dismiss request is sent only after the user confirms

#### Scenario: Stale write reloads

- **WHEN** a defer request returns 409 because the item changed
- **THEN** the board reloads and the action banner says the item changed since it was loaded

### Requirement: Decisions across all teams

The system SHALL poll `GET /api/hera/board/decision-counts` on the five-second Hera cadence (every thirty seconds while the app is in the background) and SHALL show the number of open decisions in the window toolbar and the status bar. Clicking either SHALL open a Decide sheet listing every visible coordinator in rail order with its decision, FYI and ready-action counts, beside the selected coordinator's board.

#### Scenario: Toolbar count opens Decide

- **WHEN** two teams have three open decisions between them and the user clicks the toolbar decision count
- **THEN** the Decide sheet opens listing both coordinators with their counts and shows the board of one with decisions

### Requirement: Next Decision action

The system SHALL provide a Next Decision command (Shift+Command+D) in the Go menu and the command palette, enabled when any decision is open, that opens the Decide sheet on the next coordinator with an open decision in rail order, wrapping, and expands its first open decision. A Decide… command SHALL open the sheet without moving.

#### Scenario: Cycling decisions

- **WHEN** coordinators A and C have open decisions, B has none, and the Decide sheet shows A
- **THEN** Next Decision shows C's board with its first open decision expanded, and the next press returns to A

### Requirement: Decisions count toward needs you

The system SHALL add the number of open decisions to the Dock badge and the menu-bar extra's count, and SHALL list a "Decisions Waiting…" item in the menu-bar dropdown that opens Decide, without changing which tasks count as needing input.

#### Scenario: Badge includes decisions

- **WHEN** one task needs input and two decisions are open
- **THEN** the Dock badge and the menu-bar count show 3, and the task list's Needs you group still shows only the one task

### Requirement: Clean up merged work

The system SHALL provide a "Clean Up Merged Work…" command in the Argus group of the menu bar and the command palette that opens a sheet, starts a merge-safety classification pass (`POST /api/maintenance/cleanup-candidates/compute`), and polls `GET /api/maintenance/cleanup-candidates` once a second until the daemon reports the pass finished, showing a progress indicator and the unchecked count meanwhile. Candidates SHALL be listed in Safe to clean, Not safe and Not yet checked sections, each grouped by originating coordinator (tasks with none first), with the verdict tier and reason. A candidate with no verdict yet SHALL be shown as not yet checked and never as unsafe.

#### Scenario: Progress while classifying

- **WHEN** the user opens the sheet while the daemon is still classifying three tasks
- **THEN** the sheet shows a progress indicator and "Checking 3 tasks…", and the Clean button stays disabled until the pass finishes

#### Scenario: Grouped verdicts

- **WHEN** the list holds a safe task from coordinator "alpha", a not-safe task, and a task with no verdict
- **THEN** each appears under its own section, the safe one under the "alpha" group with its tier and reason, and the unchecked one is labelled "Not yet checked"

### Requirement: Clean safe candidates with confirmation

The system SHALL offer a single "Clean N Safe…" action that, after a confirmation dialog stating the number of tasks and that their worktrees and branches are permanently deleted, calls `POST /api/maintenance/cleanup-candidates/clean` with scope `safe`. Not-safe and unchecked candidates SHALL NOT be deletable from the sheet, since the daemon cleans by scope rather than per task. After the call the system SHALL re-read the list and show a per-task result (removed or kept) with the daemon's cleaned and skipped counts; a failure SHALL surface in the action error banner and be logged.

#### Scenario: Confirmation states the count

- **WHEN** four tasks are safe and the user chooses Clean 4 Safe…
- **THEN** a confirmation reading "Clean up 4 merged tasks?" appears and nothing is deleted until the user confirms

#### Scenario: Per-task results

- **WHEN** the user confirms and the daemon reports one cleaned and one skipped because of a live team role
- **THEN** the sheet lists the removed task as Removed and the still-listed task as Kept, with "1 skipped: live team role"

### Requirement: Manage projects in Settings

The Settings window SHALL have a Projects tab listing every project from `GET /api/projects/full` with its path, branch, default backend, sandbox state and account default (from `GET /api/account-defaults`). The user SHALL be able to add a project and edit its name, path, branch, default backend, sandbox override (inherit, on or off, plus deny-read, extra-write and Apple Events lists) and per-project account. Because `PUT /api/projects/{name}` replaces the whole record, an edit SHALL resend every editable field, and SHALL omit `profile` so the stored profile is kept. A changed account SHALL be written with `PUT /api/projects/{name}/account` after the project itself, with "Global default" sending an explicit null. Client-side checks SHALL be limited to a required name and path, plus a duplicate-name check on create because the daemon silently overwrites there; every other rejection SHALL be the daemon's own message, shown inline in the editor. Deleting a project SHALL go through the app's confirmation dialog, shown in the Settings window. After any change the app SHALL reload its cached project, backend and account lists so the New Task sheet offers the change at once.

#### Scenario: Server rejection shown inline

- **WHEN** the user saves a project whose extra-write path the daemon rejects with a 400
- **THEN** the editor stays open and shows the daemon's message, and nothing else changes

#### Scenario: Account write fails after the project saved

- **WHEN** the project update succeeds but the account write is refused
- **THEN** the editor stays open, says the project was saved but its account was not, and a retry targets the saved project name

#### Scenario: New project reaches the New Task sheet

- **WHEN** the user adds project "web" and opens New Task
- **THEN** "web" is in the project picker without reconnecting

#### Scenario: Delete needs confirmation

- **WHEN** the user chooses Delete on project "web"
- **THEN** a confirmation reading "Delete project “web”?" appears in the Settings window and the project is kept until the user confirms

### Requirement: Manage backends in Settings

The Settings window SHALL have a Backends tab listing every backend from `GET /api/backends` except the built-in `dynamic` router, with its command, family kind, prompt flag, default model and a marker on the daemon's default backend. The user SHALL be able to add a backend and edit its command, prompt flag and default model; the name SHALL be fixed once created. The editor SHALL NOT offer environment variables, because the REST contract carries none, and SHALL say so. Client-side checks SHALL be a required name and command, the reserved name `dynamic`, and a duplicate-name check on create; a 403 from a non-master token SHALL be shown inline with a note that the master API token is needed. Deleting a backend SHALL go through the confirmation dialog.

#### Scenario: Blank optional fields clear

- **WHEN** the user empties a backend's default model and saves
- **THEN** the PUT body omits `model`, clearing it

#### Scenario: Device token refused

- **WHEN** the app holds a device token and the user saves a backend
- **THEN** the editor shows the daemon's 403 message with "this needs the master API token"

### Requirement: Manage accounts in Settings

The Settings window SHALL have an Accounts tab listing every account from `GET /api/accounts` with its label, name, Claude and Codex sign-in state (email, organization and plan where the daemon reports them), five-hour and weekly usage where a reading exists, and its directories. Accounts the daemon reports as not editable SHALL be marked "built-in" or "config.toml" and SHALL NOT offer Edit or Delete. The user SHALL be able to add an account (name, label, Claude config directory, Codex home) and edit an editable account's label and directories; an edit SHALL send only the changed fields. Deleting an account SHALL go through the confirmation dialog; when the daemon refuses because the account is still referenced, the Settings pane SHALL list the references it returned.

#### Scenario: config.toml account is read-only

- **WHEN** the account list includes one defined in config.toml
- **THEN** its row is tagged "config.toml" and Edit and Delete are disabled for it

#### Scenario: Referenced account delete refused

- **WHEN** the user confirms deleting account "work" and the daemon answers 409 with task "t1" and the global default as references
- **THEN** the Accounts pane shows "Still in use by tasks: t1; the global default. Clear those first." and the account stays listed

### Requirement: Sidebar blocker mark

The Hera sidebar SHALL show a warning symbol and number, described "N blocking", on a role with `board_blockers`, separate from the unread count, and SHALL treat such a role as ongoing.

#### Scenario: Read blocker

- **WHEN** a coordinator has one blocker and no unread items
- **THEN** its row shows the warning symbol with 1 and no unread capsule

