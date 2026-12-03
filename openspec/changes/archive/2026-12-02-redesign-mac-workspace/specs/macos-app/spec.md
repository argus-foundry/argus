# macos-app delta

## MODIFIED Requirements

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


The scenarios "No mutation controls are present" (Hera dual-pane detail view), "Prune stale worktrees from overflow menu", "Pin via shortcut" and "Toggle hera-managed visibility via persistent control" are restated in the base spec to match the menu-bar commands, the dedicated pin endpoint and the sidebar options menu.

## ADDED Requirements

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
