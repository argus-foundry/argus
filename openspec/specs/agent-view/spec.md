# Agent View

## Purpose

The agent view is the runtime-agnostic state and supporting widgets behind the screen where a user watches and interacts with a running agent session. It tracks which panel has focus, terminal scrollback position, and the file-diff viewer's mode and scroll, independent of the tcell/tview rendering layer. It also provides a read-mostly streaming pane that renders bytes arriving on a channel — used for plugin and settings stream sections — with optional keystroke forwarding back to the source.
## Requirements
### Requirement: Agent view default and reset state

The agent view state SHALL default to focusing the terminal panel with the diff viewer in side-by-side (split) mode and no task loaded. Resetting the state for a new task SHALL restore terminal focus, clear scroll position, last output, worktree directory, and git refresh timing, and return the diff viewer to its split default while recording the new task identity.

#### Scenario: Fresh state defaults

- **WHEN** a new agent view state is created
- **THEN** focus is on the terminal panel, the diff viewer is in split mode, and no task is loaded

#### Scenario: Reset for a new task

- **WHEN** the state is reset with a new task ID and name after a prior task left non-default values
- **THEN** the task ID and name are updated, focus returns to the terminal panel, scroll offset is zero, last output is cleared, worktree directory is empty, and the diff viewer is back in split mode

### Requirement: Focus navigation between focusable panels

The agent view SHALL allow focus to move between the terminal and the visible interactive panes in the right column, including Files and Board when present. Existing traversal at the visible edges SHALL still apply.

#### Scenario: Move right then left

- **WHEN** focus is on the terminal panel and the user moves focus right
- **THEN** focus moves into the visible right column, and moving focus left returns to the terminal panel

#### Scenario: Edges are clamped

- **WHEN** cross-tab arrows are disabled and the user moves focus left from the terminal panel or right from the right column
- **THEN** focus stays unchanged

### Requirement: Terminal scrollback bounds

The agent view SHALL scroll the terminal view up toward older output and down toward the tail. Scrolling down SHALL never move the offset below zero. Scrolling up SHALL clamp the offset to the maximum scrollable distance only when the total line count is known and positive; when the line count is unknown the offset SHALL be allowed to grow freely.

#### Scenario: Scroll up clamps to content extent when known

- **WHEN** the user scrolls up by more lines than available against a known total line count larger than the display height
- **THEN** the scroll offset is clamped to the total line count minus the display height

#### Scenario: Scroll up grows freely when total is unknown

- **WHEN** the user scrolls up while the total line count is unknown
- **THEN** the scroll offset grows by the requested amount without clamping

#### Scenario: Scroll up is bounded to zero for small content

- **WHEN** the user scrolls up but the content fits entirely within the display height
- **THEN** the scroll offset stays at zero

#### Scenario: Scroll down never goes negative

- **WHEN** the user scrolls down past the tail of the output
- **THEN** the scroll offset settles at zero

### Requirement: Git status refresh gating

The agent view SHALL report that a git status refresh is needed only when a task is loaded and the configured minimum interval has elapsed since the last refresh. With no task loaded, a refresh SHALL never be reported as needed.

#### Scenario: No task means no refresh

- **WHEN** no task is loaded
- **THEN** a git refresh is not needed

#### Scenario: Stale or never-refreshed task needs refresh

- **WHEN** a task is loaded and it has never been refreshed, or the last refresh is older than the minimum interval
- **THEN** a git refresh is needed

#### Scenario: Recently refreshed task does not refresh

- **WHEN** a task is loaded and was refreshed within the minimum interval
- **THEN** a git refresh is not needed

### Requirement: Diff viewer enter, scroll, and exit

The agent view SHALL enter diff mode for a named file with the diff scroll reset to the top, and SHALL scroll the diff up (clamped at zero) and down (clamped at the total diff lines minus the visible rows). Exiting diff mode SHALL clear the active flag, scroll position, and file name, but SHALL preserve the user's split-versus-unified preference across diff opens within the session.

#### Scenario: Enter diff resets scroll

- **WHEN** the user enters diff mode for a file
- **THEN** the diff viewer becomes active with that file name and a scroll offset of zero

#### Scenario: Diff scroll is bounded

- **WHEN** the user scrolls the diff down past the last line or up past the top
- **THEN** the scroll offset clamps to the total lines minus visible rows at the bottom and to zero at the top

#### Scenario: Exit preserves split preference

- **WHEN** the user toggles the diff to unified mode and then exits and re-enters diff mode
- **THEN** the diff viewer is no longer active after exit, its file name and scroll are cleared, and the unified preference persists across the next diff open

### Requirement: Stream pane buffers and renders streamed bytes

A stream pane SHALL consume byte chunks arriving on its source channel into a bounded internal buffer that never exceeds its configured maximum, dropping the oldest bytes when the cap is exceeded. It SHALL render the trailing lines that fit inside a bordered panel, with newlines forcing line breaks and runes past the panel width wrapping to a new line. Multi-byte UTF-8 glyphs SHALL be preserved as whole runes, ANSI escape sequences SHALL be stripped, and control characters SHALL be dropped.

#### Scenario: Rendered output strips ANSI and shows text

- **WHEN** a chunk containing ANSI color sequences and text arrives and the pane is drawn
- **THEN** the visible text appears without any escape sequences leaking into the output

#### Scenario: Bounded buffer drops oldest bytes

- **WHEN** more bytes arrive than the configured maximum buffer size
- **THEN** the internal buffer is trimmed to the trailing window and never exceeds the cap

#### Scenario: Only trailing lines are shown

- **WHEN** more lines arrive than the panel's inner height
- **THEN** the most recent lines are rendered in the viewport

#### Scenario: UTF-8 glyphs survive intact

- **WHEN** a chunk of multi-byte box-drawing glyphs is rendered
- **THEN** each glyph is preserved as a single rune rather than decomposed into raw bytes

#### Scenario: Zero or tiny rect is safe

- **WHEN** the pane is drawn with a zero-area or border-only rectangle
- **THEN** drawing completes without painting content and without error

### Requirement: Stream pane damage signal and redraw notification

A stream pane SHALL increment a monotonic damage counter each time a new non-empty chunk arrives, leaving the counter unchanged for empty chunks, so a surrounding tick loop can detect undrawn content. When a redraw callback is configured, it SHALL be invoked at least once per new non-empty chunk.

#### Scenario: Counter advances on new content

- **WHEN** a non-empty chunk arrives
- **THEN** the damage counter increases

#### Scenario: Empty chunk is a no-op

- **WHEN** an empty chunk arrives
- **THEN** the damage counter does not change

#### Scenario: Redraw callback fires on new content

- **WHEN** a redraw callback is configured and a non-empty chunk arrives
- **THEN** the callback is invoked at least once

### Requirement: Stream pane consumer lifecycle

A stream pane SHALL drain its source channel with a single consumer that exits cleanly when the pane is closed or the source channel is closed, while retaining and continuing to display already-buffered bytes after the source closes. Closing the pane SHALL be idempotent.

#### Scenario: Close stops the consumer

- **WHEN** the pane is closed
- **THEN** the consumer stops and no further chunks advance the damage counter

#### Scenario: Source close stops the consumer

- **WHEN** the source channel is closed
- **THEN** the consumer exits cleanly while previously buffered bytes remain displayable

#### Scenario: Close is idempotent

- **WHEN** the pane is closed more than once
- **THEN** no panic occurs

### Requirement: Stream pane input forwarding

A stream pane SHALL be read-only unless an input-back channel is wired. When an input-back channel is configured, the pane SHALL forward typed runes, mapped keys, and pasted text to that channel as encoded bytes; without an input-back channel its input handler SHALL be nil. Forwarding SHALL be non-blocking, dropping bytes when the channel is full and ignoring empty payloads.

#### Scenario: Keystrokes forward when wired

- **WHEN** an input-back channel is set and a rune or mapped key is entered
- **THEN** the corresponding bytes are sent to the input-back channel

#### Scenario: Pasted text forwards when wired

- **WHEN** an input-back channel is set and text is pasted
- **THEN** the pasted text bytes are sent to the input-back channel

#### Scenario: Read-only without input-back

- **WHEN** no input-back channel is configured
- **THEN** the input handler is nil and direct sends are no-ops

#### Scenario: Backpressure drops keystrokes

- **WHEN** the input-back channel is full and a keystroke is entered
- **THEN** the keystroke is dropped without blocking

### Requirement: Settings stream section connector lifecycle

A settings stream section SHALL, on focus, build a connector keyed by its scope and title, dial it within a bounded timeout, and on a successful dial send a focus signal and pump received bytes into the section's display channel using non-blocking sends that drop on backpressure. Opening a section whose key already has a connector SHALL defensively close the prior connector first. On blur, the section SHALL send a blur signal and close the connector, treating a section that was never opened as a no-op.

#### Scenario: Focus dials and pumps bytes

- **WHEN** a stream section gains focus
- **THEN** its connector is dialed, a focus signal is sent, and received bytes are delivered to the section's display channel

#### Scenario: Re-open replaces the prior connector

- **WHEN** a section is opened again while a connector already exists for its key
- **THEN** the prior connector is closed before the new one is registered

#### Scenario: Blur tears down the connector

- **WHEN** a previously opened section is blurred
- **THEN** a blur signal is sent and the connector is closed

#### Scenario: Blur without prior open is a no-op

- **WHEN** a section that was never opened is closed
- **THEN** no blur or close is invoked on any connector

### Requirement: PTY sync loop liveness is unique per task

While a task's agent view is active, including its visible Tasks rail pane, the system SHALL keep at most one live
PTY sync loop for that task at any time. The loop SHALL keep the session's PTY
size in sync with the pane and SHALL NOT queue repaints; repainting on output
is handled separately (see the terminal-rendering capability). Starting a new
loop for a task SHALL supersede any previous loop still running for that same
task; a superseded loop SHALL stop at its next liveness check regardless of
whether the agent view currently appears to be showing that task again.
Deleting a task SHALL clear its loop liveness marker so it cannot linger in
memory for the remaining life of the process.

#### Scenario: A newer loop supersedes a stale one for the same task

- **WHEN** a new PTY sync loop is started for a task while an older loop for
  that same task is still running (e.g. the view was left and returned to
  faster than the older loop's own check interval)
- **THEN** the older loop's next liveness check reports that it must stop,
  even though the agent view currently shows that task again

#### Scenario: Deleting a task clears its liveness marker

- **WHEN** a task with a tracked loop liveness marker is deleted
- **THEN** the marker is removed so it does not persist for a task that no
  longer exists

#### Scenario: The loop keeps PTY size in sync without repainting

- **WHEN** the pane's size changes while the agent view is active
- **THEN** the loop applies the pending PTY resize off the UI goroutine and does not itself queue a repaint

#### Scenario: The Tasks rail keeps its viewed task's size loop alive

- **WHEN** the Tasks rail is showing a task's terminal while the app remains in task-list mode
- **THEN** the current PTY sync loop remains live for that task, and a hidden rail or a superseding generation stops it

### Requirement: The size-drift kick preserves the user's place and input

Every size-drift kick, whether automatic (setting on) or requested with the re-render hotkey, SHALL fire only when the agent is idle, not blocked on a prompt, the pane is at the bottom of its scrollback, and the composer holds no unsent text. When the pane is scrolled up or unsent text is present, the kick SHALL be deferred, SHALL keep its drift anchor, and SHALL re-arm through the existing debounce (automatic) or retry (hotkey) once the pane is back at the bottom and the draft is clear. Every kick and deferral SHALL be logged. With `ui.rerender_keep_place` off the behavior SHALL be unchanged from before this requirement.

#### Scenario: Idle at the bottom, empty composer

- **WHEN** the width drifts past the margin, the agent is idle, the pane is at the bottom and the composer is empty, and a kick is requested (automatic with the setting on, or the hotkey)
- **THEN** the kick fires (after the existing debounce when automatic)

#### Scenario: Scrolled up while reading

- **WHEN** a kick becomes eligible while the pane is scrolled up
- **THEN** no kick fires and a deferral is logged

#### Scenario: Back at the bottom

- **WHEN** the user scrolls back to the bottom after a scroll deferral
- **THEN** the kick fires after the debounce

#### Scenario: Unsent text defers the kick

- **WHEN** a kick becomes eligible while the composer holds unsent text
- **THEN** no kick fires until the draft clears

#### Scenario: Draft signal order

- **WHEN** the composer-draft question is asked for a session
- **THEN** the signals are consulted in order: the draft-aware mod's report, then the rendered Claude composer (when it is found on screen), then the TUI-local typed-since-submit flag; a source that cannot answer (composer not found) falls through to the next and is never read as an empty composer

### Requirement: A width change resizes the agent without restarting it

With `ui.auto_rerender_on_resize` off (the default), when the agent view's pane width changes (window resize, Ctrl+Z fullscreen toggle, task switch at a different width) the TUI SHALL resize the PTY (SIGWINCH) and SHALL NOT stop, kill, or resume the agent. The live region is repainted by the agent itself. Existing scrollback SHALL keep the width it was authored at and SHALL be displayed per authored-width segment.

#### Scenario: Resize does not restart

- **WHEN** the pane width changes by 40 columns with the setting off
- **THEN** the PTY is resized, the session keeps its PID and session ID, and no kick or deferral is logged

#### Scenario: Fullscreen toggle does not restart

- **WHEN** the user toggles Ctrl+Z twice with the setting off
- **THEN** no kill+resume happens and the live region is repainted by the agent

### Requirement: Owed re-render notice on the pane frame

When the setting is off and the pane's width differs from the session's authored width (the existing drift predicate: `|paneCols - initCols|` or `|paneCols - committedCols|` at least `RerenderMargin`), the agent view's frame SHALL show a notice on the right side of its top border, mirroring the left-side title, reading `width changed · <key> re-render` where `<key>` is the live binding of `agent.rerender` (or a palette pointer when unbound). The notice SHALL clear after a re-render completes, when the width returns inside the margin, and on rebind. Transitions SHALL be logged once each, not per frame.

#### Scenario: Notice appears on drift

- **WHEN** the pane is narrowed by at least the margin
- **THEN** the top border's right side shows `width changed · ctrl+n re-render`

#### Scenario: Notice clears when width returns

- **WHEN** the pane returns to within the margin of the authored width
- **THEN** the notice disappears and a `cleared` line with reason `width-returned` is logged

#### Scenario: Notice never covers content

- **WHEN** the pane is narrower than the notice plus the title
- **THEN** the notice is truncated or omitted and the title and terminal content remain intact

### Requirement: Owed notice is clickable

A left click on the owed re-render notice SHALL run the same on-demand re-render as the hotkey, subject to the same safety gates. A click anywhere else on the border or pane SHALL keep its existing behaviour, and the click SHALL NOT be forwarded to the PTY.

#### Scenario: Click re-renders

- **WHEN** the notice is showing, the agent is idle and the user clicks the notice
- **THEN** the session is re-rendered at the pane width and the notice clears

#### Scenario: Click elsewhere is unchanged

- **WHEN** the user clicks the pane body while the notice is showing
- **THEN** no re-render runs and click handling is as before

### Requirement: On-demand re-render hotkey

The `agent.rerender` action SHALL stop and resume the focused agent at the current pane width, including when the width already matches. It SHALL bypass debounce, automatic retry timers and the scrolled-up keep-place hold in both Tasks and Hera, including a remote TUI. A first press on a busy, prompt-blocked or draft-holding agent SHALL queue with an explanation, the existing "Re-render pending" status, and a hint naming the live rerender binding to press again to force. A second explicit invocation on the same pane and process within three seconds SHALL bypass busy, prompt and unsent-draft checks. A different pane/process or an expired window SHALL begin a fresh safe request. Automatic queue retries SHALL never arm or consume the double-press window. Both Tasks and Hera SHALL retry a queued safe request on the next UI tick while its pane is visible, without the automatic dwell or backoff, until it succeeds or 10 minutes pass. Each invocation and safety override SHALL be logged. Process identity, resumable session/transcript, in-flight restart, resident ownership, graduation and operation-lock guards SHALL remain enforced on both presses. Automatic rerenders SHALL retain all existing gates and width-margin behavior.

#### Scenario: Hotkey re-renders

- **WHEN** the notice is showing, the agent is idle and the user presses the bound key
- **THEN** the session is stopped and resumed at the pane width and the notice clears

#### Scenario: Hotkey ignores the scroll hold

- **WHEN** an idle agent's pane is scrolled up and the user requests a forced rerender
- **THEN** repair begins without waiting for the bottom, the debounce dwell or an automatic retry timer

#### Scenario: Hotkey respects the prompt gate

- **WHEN** the agent is blocked on an AskUserQuestion prompt and the user presses the key once
- **THEN** the agent is not stopped and a queued notice explains how to force

#### Scenario: Hotkey with no drift

- **WHEN** the width is inside the margin and the user presses the key
- **THEN** the agent stops and resumes at the pane's current width

#### Scenario: Second press overrides work-loss gates

- **WHEN** a busy, prompt-blocked or draft-holding agent queues on the first press and the same pane receives a second press within three seconds
- **THEN** the agent stops and resumes without waiting for those gates to clear

#### Scenario: Confirmation window expires

- **WHEN** more than three seconds pass before a second press
- **THEN** the new press queues safely and begins a fresh confirmation window

#### Scenario: Queue retries cannot confirm a force

- **WHEN** the UI tick retries a queued busy request within the confirmation window
- **THEN** the agent remains running and only a second explicit invocation can bypass its safety checks

#### Scenario: Hard restart guards survive confirmation

- **WHEN** a second press would target a replaced process, a pending restart, a missing transcript or a task whose restart belongs to graduation/resident ownership
- **THEN** the existing hard guard prevents an unsafe restart

#### Scenario: Queued request stays with its process

- **WHEN** the process that queued a safe rerender is replaced before the retry
- **THEN** the queued request is dropped instead of restarting the replacement

#### Scenario: Remote force needs explicit identity

- **WHEN** a remote client sends `rerender_force` without `rerender_now` or a positive `expected_pid`
- **THEN** the request is rejected without restarting a session

#### Scenario: Automatic no-drift evaluation preserves explicit intent

- **WHEN** an explicit same-width request is queued and an automatic evaluation finds no width drift
- **THEN** the queued explicit request remains pending

#### Scenario: Queued Hera request retries when safe

- **WHEN** a Hera forced rerender queues while busy and the agent becomes idle
- **THEN** the next UI tick retries at that pane's current width without a 300ms dwell or 10s retry delay

### Requirement: Setting restores the automatic size-drift kick

With `ui.auto_rerender_on_resize` on, the automatic size-drift kick SHALL behave exactly as before this change (entry-time evaluation, debounce, retry, all gates), the owed notice SHALL NOT be shown, and the hotkey SHALL still work.

#### Scenario: Setting on restores the kick

- **WHEN** the setting is on and the width drifts past the margin with an idle agent
- **THEN** the kick fires after the existing debounce as before

### Requirement: Tasks-tab pane re-resolves a dead handle and Enter never restarts a live agent

The Tasks-tab agent pane SHALL, on each tick, replace a dead session handle with a live, different handle when the daemon still reports the session alive. Enter on a pane without a live handle SHALL first re-check liveness: if the daemon reports the session alive it SHALL attach the fresh handle and SHALL NOT call startSession or change the task status; only an absent session proceeds to startSession.

#### Scenario: Stream lost, agent alive

- **WHEN** the pane holds a dead handle and the daemon reports the agent alive
- **THEN** the next tick (or Enter) attaches a fresh handle, the task status is unchanged, and no "session already exists" error occurs

#### Scenario: Agent really gone

- **WHEN** the daemon reports no session and the user presses Enter
- **THEN** startSession runs as before

### Requirement: Task board in the agent view

When the Tasks board preference is enabled, the TUI task view SHALL always show the current task's board in the right rail for every task that can own a board: an unarchived ordinary task without a team binding, or the owner of a solo or coordinator board. A task with no board yet SHALL show an empty board and SHALL NOT create board storage. Hera workers and freelancers have no task board and SHALL keep the right rail without a board. There SHALL be no per-task toggle and no display preference.

In the split layout the right rail SHALL be divided into equal halves: the task's Git and GitHub area with Workspace in the top half, and the board in the bottom half. The agent checklist, when shown, SHALL sit in the bottom half above the board. In full-screen focus mode the right rail SHALL contain only the board. File browsing and diff access SHALL remain available in the split layout. The persistent left task navigation SHALL continue to obey its own setting. The board SHALL let the user browse the current task's items by kind and open Decide on the board or a selected item. Layout changes SHALL NOT alter board items.

A positive current-task board attention count SHALL remain visible whenever the board is collapsed for lack of room and SHALL follow Decide attention rules. An incoming item SHALL update the board without taking focus. A discoverable, rebindable Decide action SHALL open the current task's board from either layout when a board exists.

#### Scenario: Expanded right rail

- **WHEN** the board is visible in the split layout
- **THEN** the right rail is wider than the layout without a board and shows Git and GitHub with Workspace in its top half and the board in its bottom half

#### Scenario: Keep the board in focus mode

- **WHEN** the user enters full-screen focus mode on a board-capable task
- **THEN** the right rail shows only the board, the Git and GitHub area is collapsed, and the left task navigation follows its own preference

#### Scenario: Task without a board yet

- **WHEN** the user opens a plain task that has never posted a board item
- **THEN** the right rail shows an empty board reading "No open board items", and no board is created

#### Scenario: First item arrives

- **WHEN** a plain task posts its first board item while its agent view is open
- **THEN** the item appears in the already-visible board without moving input focus or changing terminal width

#### Scenario: Board arrival with the board closed

- **WHEN** the selected task posts an item needing attention while the board is collapsed for lack of room
- **THEN** the count refreshes without reopening the rail, changing terminal width, or moving input focus

#### Scenario: Show the board on demand

- **WHEN** the user turns the Tasks board setting off and later back on while a board-capable task is open
- **THEN** the right rail disappears and returns without a zoom change, and the status bar still shows any positive attention count

#### Scenario: Hera worker

- **WHEN** the user opens a Hera worker's agent view
- **THEN** no board appears and the right rail keeps its Git and Workspace layout

#### Scenario: Open a selected item

- **WHEN** the user selects a board item in the right rail and opens Decide
- **THEN** Decide opens on the same task board and focuses that item

#### Scenario: Narrow terminal

- **WHEN** the terminal becomes too narrow to show the board rail alongside a usable terminal pane
- **THEN** the board collapses while retaining the attention count and direct Decide action, and returns when the available width recovers

#### Scenario: Switch tasks

- **WHEN** the user switches from a task with a populated board to another task
- **THEN** the right rail and status bar show only the new task's board state, and nothing carries over from the previous task

### Requirement: Shared terminal board presentation

The task rail and coordinator page SHALL render rounded board panels and cards with matching styles. Their outer border and title SHALL use the shared focused pane style while the board has keyboard focus and the shared unfocused pane style otherwise. When a title count pill is displayed, it SHALL use the same blue styling in either focus state. Tabs SHALL show open-item counts, using gradient badges for positive counts and Nerd Font caps when enabled. A 44-column content area SHALL use Dec, FYI, Act and Todo labels. Visible PR state in the task rail SHALL use a green chip, and available board context usage SHALL use a segmented gradient meter.

#### Scenario: Browse an open decision

- **WHEN** the operator expands a structured decision
- **THEN** each option has a numbered display chip and the recommendation has a tinted row, a pastel Recommended chip and an italic pastel-blue rationale where present

#### Scenario: Browse recent resolutions

- **WHEN** the current board has recently resolved items matching the kind filter
- **THEN** their cards show struck-through subjects and gradient check chips without changing the open counts or the open-item cursor

#### Scenario: Animate a selected card

- **WHEN** the selected card has a visible border on the front page and the terminal has focus
- **THEN** the board draws a one-cell tinted ring and cycles the border through violet, indigo, cyan and pastel blue at about six frames per second
- **AND** timer frames update only the visible selected border

#### Scenario: Pause the selected border

- **WHEN** the selected border is hidden or the terminal loses focus
- **THEN** the animation pauses until the border is visible and the terminal has focus again

#### Scenario: Move keyboard focus between panes

- **WHEN** keyboard focus enters or leaves a board in the Tasks or Hera tab
- **THEN** its outer border and title use the shared pane style for the new focus state
- **AND** a visible title count pill retains its blue styling

### Requirement: Tasks board enable preference

The TUI SHALL expose a persistent Tasks board toggle under Settings → Appearance. It SHALL default to enabled and SHALL be the only control over Tasks board visibility. Disabling it SHALL hide the Tasks board in both agent layouts, including task previews. Re-enabling it SHALL show the board again on every board-capable task. The change SHALL apply without restarting and SHALL preserve Hera board availability. Settings SHALL NOT offer a Tasks board display preference, and a leftover `ui.task_board_display` value or `agent.task_board` keybinding SHALL be ignored.

#### Scenario: Existing settings

- **WHEN** the toggle has never been saved
- **THEN** the Tasks board shows on every board-capable task

#### Scenario: Disable and re-enable

- **WHEN** the user turns the Tasks board off and then back on in Settings
- **THEN** the board is hidden while off and shows again when enabled, within the same running TUI

#### Scenario: Persist selection

- **WHEN** the user saves the Tasks board toggle and reopens Settings or restarts the TUI
- **THEN** the saved state is used

#### Scenario: Leftover display preference

- **WHEN** `config.toml` still sets `ui.task_board_display` or binds `agent.task_board`
- **THEN** the TUI starts normally and the board follows only the Tasks board toggle

### Requirement: Focused Tasks board opens Decide

With a Tasks board focused, the TUI SHALL resolve the `hera_board.decide` binding, default `o`, and use the existing Tasks palette action to open that board in Decide. The footer and help SHALL show the binding. The shortcut SHALL leave terminal and text input keystrokes available to the focused input.

#### Scenario: Open Decide with the selected item

- **WHEN** the user presses the board's Decide binding while focused on a Tasks board with a selected item
- **THEN** Decide opens on that task's board and selected item using the existing browser launch path

#### Scenario: Type in the terminal or a text input

- **WHEN** the user presses the board's Decide binding while the agent terminal or a text input owns the keyboard
- **THEN** the key goes to the focused input

### Requirement: Filter changed files in the Workspace pane

The TUI task view SHALL provide a rebindable Workspace filter action, defaulting to `/`, while the Workspace pane has focus. While editing, typed and pasted text SHALL narrow the current task's changed files by case-insensitive relative-path substring matches (all whitespace-separated terms must match). The filter SHALL include files inside collapsed directories, use the existing changed-file scope, and SHALL NOT perform Git or filesystem work synchronously on the UI thread. Matching rows SHALL show relative paths and retain normal file navigation and actions. Registered artifacts SHALL remain separate and unfiltered.

#### Scenario: Filter a changed file inside a collapsed directory

- **WHEN** the Workspace pane is focused and the user presses `/` and types a query matching a changed file inside a collapsed directory
- **THEN** the file appears by its relative path without having to expand the directory
- **AND** nonmatching changed files are omitted

#### Scenario: Confirm or clear the filter

- **WHEN** the user presses Enter while editing
- **THEN** the query remains visible and active, and subsequent navigation and file actions act on the filtered list
- **WHEN** the user presses Esc while editing or while a query is active in the focused Workspace pane
- **THEN** the filter clears, the normal tree returns, and the task view stays open

#### Scenario: No files match

- **WHEN** the changed-file inventory has loaded and no files match the query
- **THEN** the Workspace indicates that no changed files match
- **AND** file actions do not target a hidden row

#### Scenario: The filter is scoped to the active task and pane

- **WHEN** the user switches tasks
- **THEN** the next task starts with no Workspace filter and any late search results from the previous task are ignored
- **WHEN** the user types `/` with the agent terminal focused
- **THEN** it keeps its existing terminal behavior

### Requirement: Task board item controls

A focused task board SHALL honor every item control of the coordinator board through the same active `hera_board` bindings: tab and item movement, Enter expansion marking a human-facing item read, reply, clear, defer, deferred visibility, finished visibility, copy, Start it, numbered decision answers and Decide. Reply SHALL paste the item subject and id followed by two newlines into the task agent's composer with user input origin, focus the terminal and submit nothing. While the task board has focus, none of these keys SHALL reach the agent terminal, and Escape SHALL return focus to the terminal.

The status bar SHALL list the board's keys while the task board has focus. An unfocused task board SHALL show how to focus it.

#### Scenario: Dismiss an FYI

- **WHEN** the user presses `x` on an open FYI in the focused task board
- **THEN** the FYI is resolved by the human, it leaves the panel and the agent terminal receives no input

#### Scenario: Reply from the task board

- **WHEN** the user presses `r` on an item in the focused task board of a live session
- **THEN** the task agent's composer holds the reply prefix, the terminal has focus and nothing is submitted

#### Scenario: Unfocused task board

- **WHEN** the task board is visible while the agent terminal has focus
- **THEN** its footer names the focus-right key

### Requirement: Task board focus is exclusive

The task view SHALL draw at most one panel as focused. When focus leaves the task board by any key or click, including to the Tasks rail, the agent terminal, Workspace, the checklist, the Git panel, another task or out of the agent view, the board SHALL use the unfocused border and footer and its item keys SHALL NOT act. The Git panel takes no keyboard focus: clicking it while the board or checklist has focus SHALL return focus to the agent terminal.

#### Scenario: Move from the board to the Tasks rail

- **WHEN** the board has focus and the user moves to the Tasks rail by key or click
- **THEN** only the Tasks rail is drawn focused, the board footer names the focus-right key and `x` clears no board item

#### Scenario: Click the Git panel

- **WHEN** the board has focus and the user clicks the Git panel
- **THEN** the agent terminal has focus and the board is drawn unfocused

#### Scenario: Open another task

- **WHEN** the board has focus and the user switches task, or leaves the agent view and enters it again
- **THEN** the board is drawn unfocused

