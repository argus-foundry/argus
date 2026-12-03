## ADDED Requirements

### Requirement: Coordinator-owned task lifecycle

A board Task SHALL be owned by the coordinator role of a team or the owner role of a solo task board and use the existing numeric board ID, subject and body. The board post, update, list and resolve MCP tools SHALL support `task` in either scope, including explicit orchestrator disambiguation or `scope=task`. Authored open states SHALL be `pending`, `in_progress`, `blocked`, `ready_to_release` and `deferred`. A task resolved Done SHALL have state `done`. Blocked SHALL require exactly one primary reason `aaron`, `external`, `waiting_turn` or `stuck` and a nonblank single-line detail of up to 240 UTF-8 bytes. Leaving Blocked SHALL clear its blocker. Omitted fields SHALL be preserved on update except for this blocker clear. Links SHALL be explicitly clearable. Incompatible fields and conversion into or out of Task SHALL be rejected atomically.

A board owner SHALL resolve a completed Task as Done, or an abandoned/transferred Task as Dropped with a nonblank note. Both SHALL stay in explicit role-scoped resolved history and leave the open view immediately. Dropped SHALL retain the last authored work state and expose the terminal outcome separately. Resolved Tasks SHALL be immutable. History SHALL preserve identity, links, last evidence and resolution details. Task resolution SHALL never enqueue a human completion notice.

#### Scenario: Update a blocked task

- **WHEN** the owner changes a Task blocked on a named dependency to In progress
- **THEN** the task keeps its ID and links and clears its blocker atomically

#### Scenario: Invalid or unowned update

- **WHEN** a caller without ownership edits a Task, or its owner posts a blocked Task with no explanation or with decision options
- **THEN** no task, evidence or board notice changes

#### Scenario: Drop a transferred task

- **WHEN** the coordinator resolves a Task as Dropped with a note naming the receiving coordinator and task
- **THEN** the record disappears from the open task list and remains in resolved history with the note, outcome and link evidence

### Requirement: Linked evidence and effective task state

A Task SHALL support one optional same-orchestrator role or plan-node link and one optional canonical GitHub PR URL, independently. The tracked PR SHALL be the explicit URL when supplied, otherwise the PR recorded for the linked worker or materialized node when available. The last discovered URL SHALL survive temporary unavailability or archive of the same work link. Reads SHALL report the stored coordinator state and the effective state alongside available worker, plan, PR and current-head check evidence and availability. Planned node identity SHALL survive materialization. Missing or archived links SHALL remain identifiable and expose available status. Automatic refresh SHALL preserve the item ID, authored state, blocker and authored revision. Evidence SHALL be scoped to the current link, and obsolete observations SHALL NOT replace newer evidence.

An open Task's effective state SHALL equal its authored state except when a tracked PR fails the Ready to release evidence rule. An open tracked PR SHALL qualify only when it is non-draft, the most recent lookup succeeded, the observation is at most five minutes old, and current-head checks pass or the no-CI override applies. Confirmed merge evidence for the current tracked PR SHALL also qualify. Failure SHALL take priority over pending when classifying checks and absence of checks SHALL be distinct from passing. When the rule suppresses readiness, effective state SHALL be In progress and the read SHALL explain the limiting evidence with the authored state still visible. A Task with a tracked PR SHALL resolve Done only after that PR is confirmed merged. An open, closed-unmerged or unverified PR SHALL cause the attempt to fail with its reason and preserve the previous authored state. Worker status and PR state SHALL never close the story automatically.

#### Scenario: A planned node gains a pull request

- **WHEN** a task's linked plan node materializes and its worker records a PR
- **THEN** the task retains its node link and begins showing the discovered PR and CI evidence
- **AND** a subsequently supplied explicit PR URL takes precedence over the discovered one

#### Scenario: Checks pass and then the PR head changes

- **WHEN** a coordinator marks a linked task Ready to release with fresh passing checks and the next observation finds a new head with pending checks
- **THEN** the task moves from Ready to release to In progress with the CI reason, preserving its authored Ready to release state and revision

#### Scenario: Open pull request contradicts completion

- **WHEN** a coordinator attempts Done while the linked PR is open
- **THEN** completion is refused and the open task remains visible
- **AND** after the PR merges the task stays visible until the coordinator confirms Done

#### Scenario: Explicit blocker outlives changed worker evidence

- **WHEN** the linked worker reports Done while the coordinator's task is blocked on approval from Aaron
- **THEN** linked status changes and the task remains Blocked on Aaron with the coordinator's explanation

#### Scenario: Latest evidence unavailable

- **WHEN** a tracked open PR's passing observation becomes stale or refresh fails
- **THEN** the read exposes the stale evidence and Ready to release ceases to be the effective state

### Requirement: Coordinator override for a pull request without checks

The coordinator SHALL be able to write `task.allow_no_ci=true` through the board MCP tools as an explicit confirmation that the tracked PR intentionally has no CI. The write SHALL require a resulting authored state of Ready to release and a fresh, successful observation of an open non-draft PR with current-head checks class `none`. The system SHALL reject invalid writes atomically. It SHALL persist the flag and bind the grant to the verified PR identity and head SHA. The grant SHALL apply only while the same PR/head meets the original observation criteria. Pending, failing, unknown or stale checks evidence, a draft or a closed PR SHALL never qualify through the grant.

Explicit false, an authored departure from Ready to release, an authored change to either link, or resolution SHALL clear the grant unless the same write establishes a valid replacement. A refresh showing a different tracked PR or head SHALL make the grant inactive without changing the authored revision. The read projection SHALL distinguish an authored grant from an active grant. Both TUI and web SHALL label an active grant `No CI override` in the compact row and expanded evidence. Expanded evidence SHALL also explain an inactive stored grant.

#### Scenario: Authorize an open PR without checks

- **WHEN** a coordinator marks a Task Ready to release with `allow_no_ci=true` and fresh evidence shows an open non-draft PR with no checks
- **THEN** the grant is stored against that PR/head and both clients show Ready to release with No CI override

#### Scenario: Reject unsuitable override evidence

- **WHEN** a coordinator sets `allow_no_ci=true` without an authored Ready to release state or tracked PR, or with pending, failing, unknown or stale evidence, passing checks, a draft or a closed PR
- **THEN** the write is rejected without changing the task

#### Scenario: Existing override becomes inactive

- **WHEN** the next observation shows a different head with no checks or the existing head's checks become pending
- **THEN** the task shows In progress with an inactive override and its authored revision is preserved
- **AND** a fresh eligible head requires its own explicit override

#### Scenario: Clear a stored override

- **WHEN** the coordinator sets the flag false or moves the task to Deferred
- **THEN** the grant is cleared and a later Ready to release update without a new override requires ordinary PR evidence

### Requirement: Quiet task views

A Task SHALL never contribute to unread or attention counts, mailbox badges, automatic board landing, resident board auto-show or needs-input jumps, regardless of state, links or edits. Task rows SHALL support inspection without changing read or response state. Human mutation routes and local board handlers SHALL refuse task acknowledge, defer, clear, answer, annotation and completion. Coordinator and solo task boards SHALL expose Decisions, FYIs, Actions, Todos and Tasks in the same order, with the same per-kind filtering and counts. The terminal board SHALL initially select the first tab with visible open items, or Decisions on an empty board. The Tasks tab SHALL show open items in effective-state order Ready to release, In progress, Blocked, Pending, Deferred and then ascending ID. The compact row SHALL show subject, effective state, blocker category and detail for blocked tasks and a short PR/CI signal when linked. Expanded rows SHALL show the complete blocker detail, body, links, evidence and any authored/effective disagreement. Human defer controls SHALL leave coordinator-deferred Tasks visible.

#### Scenario: Task blocked on Aaron without a request

- **WHEN** a board contains only Tasks, including one whose blocker is Aaron, and a Task receives a material edit or an evidence update
- **THEN** no attention badge, landing or jump is armed and the Tasks tab shows the updated work
- **AND** a separately posted actionable Decision or Action can still trigger attention under its existing rules

#### Scenario: Human attempts to clear a task

- **WHEN** Aaron expands or attempts to defer or clear a Task from a client
- **THEN** expansion is read-only and the mutation does not change the authored task or trigger a notice

### Requirement: Finished work in the Tasks tab

The TUI and web Tasks tabs SHALL provide a Show finished toggle, initially off in a fresh session or page. The toggle SHALL append the selected board's Done and Dropped tasks after open work in a Finished section ordered by descending resolution timestamp then ascending ID. Finished rows SHALL show the outcome in the compact view and the outcome and any resolution note in the expanded view. The toggle SHALL preserve the open Tasks count, human attention and pending response state. Hiding finished work SHALL clear selection and expansion of hidden rows and move the cursor to an open item if one exists. Finished rows SHALL remain read-only.

#### Scenario: Inspect completed and dropped work

- **WHEN** Aaron enables Show finished on a board with open, Done and Dropped tasks
- **THEN** finished outcomes appear below open work and an expanded Dropped row shows the coordinator's note
- **AND** the count and attention signals stay the same

#### Scenario: Hide a selected finished row

- **WHEN** Aaron has expanded a finished task and turns Show finished off
- **THEN** its row and expansion disappear and selection returns to open work if any exists

### Requirement: Open task context survives coordinator recovery

Coordinator join/reclaim, status responses and Hera recycle seed context SHALL include a role-scoped summary of open Tasks from the current board alongside existing board recovery information. The separate resident recycle seed and the supervisor-restart recovery note SHALL include the same Task summary. It SHALL show up to 20 tasks in Tasks tab order with ID, subject, effective state and blocker detail where applicable, give total and omitted counts, and direct the coordinator to `hera_board_list(kind="task")` for the full list. The summary SHALL include Pending and Deferred tasks in that ordering and exclude completed/dropped items. It SHALL use stored data and cached evidence without waiting for network I/O or mutating read state. A load error SHALL identify the board as unavailable and reference the list operation.

#### Scenario: Fresh coordinator has work in several states

- **WHEN** a coordinator with a ready story, a story blocked on a vendor and a deferred story recycles
- **THEN** the seed identifies each by ID and state, shows the vendor explanation, and links the coordinator back to the list for full detail

#### Scenario: Bounded recovery

- **WHEN** the coordinator reclaims a board with 25 open tasks and ten resolved ones
- **THEN** the summary lists 20 in Tasks tab order and says five more open tasks are available through the list tool

## MODIFIED Requirements

### Requirement: Durable coordinator-owned board

The system SHALL store stable numeric-id items owned by coordinator role, with decision/fyi/action/todo/task kind, one-line subject, body, created/updated timestamps, read state, resolved state, resolver and optional resolution note. Agent board tools SHALL authorize a real coordinator binding or the task's own solo board binding for all item kinds as defined by Task-owned board creation. Material edits to human-facing kinds SHALL mark unread and identical edits SHALL preserve read state. Task rows SHALL remain read without acknowledgment and publish their own authored changes.

#### Scenario: Material edit and recycle

- **WHEN** a coordinator changes a read item's body and its session recycles
- **THEN** the same role retains the same unread item id and the fresh coordinator sees open ids and subjects in join, status and recycle context

#### Scenario: Ownership enforcement

- **WHEN** a worker or another coordinator attempts to mutate an item
- **THEN** the operation is rejected without changing the item

#### Scenario: Edit races a read acknowledgment

- **WHEN** the agent materially edits an item after Aaron expands its prior revision but before the asynchronous read acknowledgment commits
- **THEN** the edited item remains unread

### Requirement: Human board interaction

The TUI SHALL render collapsed entries with bold kind/id/subject headers, support j/k and arrows, Enter expansion marking human-facing kinds read, r reply and x clearing for supported kinds as defined by Action and board todo controls. Reply SHALL focus the coordinator and paste the subject/id followed by two newlines with user input origin, without submitting. Decision dismissal SHALL durably notify its coordinator; resolution SHALL record the human as resolver.

Collapsed headers SHALL truncate with a trailing ellipsis when necessary, reserving space for the unread ` •` marker. Expanded headers SHALL show the full subject wrapped at word boundaries with continuation lines aligned under the subject's first character; all header lines SHALL be bold and only the selected first line SHALL be reverse-selected. The unread marker SHALL remain visible on the first header line. Indentation SHALL shrink in panes too narrow for the prefix.

Bodies SHALL wrap at word boundaries in display columns, preserve interior blank lines, and hard-break only tokens longer than the available line. Paired `**bold**` spans SHALL render bold without markers. Lines beginning `- `, `* ` or a number then `. `, optionally preceded by spaces, SHALL wrap with a hanging indent under the item text, nesting one level per two leading spaces. Unknown syntax SHALL stay literal. Wide runes SHALL not overwrite borders. Scrolling and cursor follow SHALL account for every wrapped header and body line while keeping the selected header visible after navigation.

#### Scenario: Reply composition

- **WHEN** Aaron presses r on an item in the focused board
- **THEN** the coordinator composer contains the reply prefix with an empty line ready for typing and no submission occurs

#### Scenario: Decision dismissal

- **WHEN** Aaron dismisses a decision
- **THEN** it is resolved by human and the coordinator inbox durably records that it was dropped
- **AND** resolution and notice commit atomically; the unread notice is delivered through the normal notifier as a bridge plugin-framed turn or PTY fallback, labelled `Aaron (board)` in doorbells, inbox/history and bridge mail UI

#### Scenario: Dismissal before binding or notification enqueue

- **WHEN** a human decision dismissal commits before the coordinator is bound or the process exits before enqueue
- **THEN** the pending notice remains durable and the notification tick delivers it after a live binding exists; repeated dismissal creates no second notice

#### Scenario: Expanded readable content

- **WHEN** an expanded item contains a long subject, ordinary words, blank lines, an overlong token and wide runes
- **THEN** its full bold subject hangs under the first subject character, its body wraps words while retaining blank lines and splitting only the overlong token, and wide runes stay inside the panel

#### Scenario: Bold and bullet body

- **WHEN** a body contains paired bold spans, bullet lines, unmatched markers and other markdown syntax
- **THEN** paired bold spans lose their markers and paint bold across wraps, bullet and numbered continuations align under their text, nested items indent one level per two spaces, and unmatched markers and unknown syntax remain literal

#### Scenario: Collapsed unread subject

- **WHEN** an unread collapsed item's subject exceeds the panel width
- **THEN** the subject ends with an ellipsis followed by a visible unread marker

#### Scenario: Cursor follows wrapped headers

- **WHEN** a wrapped expanded header pushes another item's selected header below the visible region and Aaron navigates to it
- **THEN** the selected header scrolls into view above the reserved hint row, and navigating back reveals the expanded item's selected first header line

### Requirement: Coordinator maintenance guidance

Coordinator orientation and builtin Hera guidance SHALL instruct agents to put human decisions and attention on the board, rewrite superseded items, and resolve settled items including completed follow-up after a human reply. The `hera_board_*` tool description, builtin skill and orientation SHALL also tell coordinators to format each body for scanning: one short lead sentence, a blank line, then one `- **Label:** detail` bullet per fact or option (two-space `  - ` sub-bullets, each decision option its own bullet plus a recommendation bullet, links on their own bullet), never a wall of prose.

The same guidance SHALL tell coordinators to post a decision as structured whenever it has distinct options: two to four options, always a recommendation with a reason, with the body stating only the situation and the options appearing only in `options`. It SHALL tell coordinators that Aaron presses `o` on the board to answer a round of decisions in the browser, that each answer arrives as one summarized message in which the listed items are already resolved, that `Still open` items need follow-up, and that a "Something else" answer's note is the answer.

The board tool description, builtin Hera skill and coordinator spawn/reclaim orientation SHALL additionally explain typed range annotations and require coordinators to address each comment, retrieving full response receipts when summaries are shortened. They SHALL distinguish feedback-only open decisions from answered decisions and update settled follow-up on the board.

Orientation and builtin Hera guidance SHALL direct coordinators to maintain Tasks through pending, active, deferred and completed stages, refresh their assessment when linked evidence changes, and file any attention request as a separate action or decision.

#### Scenario: Annotated feedback arrives

- **WHEN** a coordinator receives a summary with several typed quoted comments
- **THEN** its guidance requires addressing each annotation and does not treat a comment-only decision as resolved

#### Scenario: Fresh coordinator

- **WHEN** a coordinator starts or reclaims its role
- **THEN** it receives the maintenance rule, human board item IDs and subjects, and the open Tasks summary

#### Scenario: Decision with options

- **WHEN** a coordinator reads the board tool description, builtin skill or orientation
- **THEN** it is told to post a decision that has distinct options as a structured decision with a recommendation and reason

#### Scenario: Answers arrive

- **WHEN** a coordinator receives Aaron's summarized answers
- **THEN** its guidance tells it the listed items are already resolved and to follow up on any still-open items

### Requirement: Focus-aware board hint row

The TUI SHALL reserve the bottom interior row of every visible board for a single muted hint, including empty boards. Unfocused boards SHALL show `⌘→ open board · p plan`; focused boards SHALL show `←/→ tabs · j/k move · ⏎ expand · r reply · x clear · c copy · d defer · D deferred · o decide · p plan · ctrl+q back` with default bindings. Rebindable labels SHALL come from the active keymap; structural focus, Enter and back labels SHALL reflect the actual fixed keys. In Tasks, the hint SHALL omit clear, defer and deferred-visibility controls, include the Show finished binding, and continue to show the tab, movement, expansion and browser controls. Items SHALL scroll above the hint. Narrow panes SHALL clip the hint to available cells without wrapping, overflow or item overlap.

#### Scenario: Unfocused and empty board

- **WHEN** the board is visible without focus, including with no open items
- **THEN** the bottom interior row shows the muted open-board and plan hint

#### Scenario: Focused board with many items

- **WHEN** focus enters a board whose items exceed its height
- **THEN** the bottom interior row shows movement, expand, reply, clear, copy, defer, deferred visibility, decide, plan and Ctrl+Q back hints while the selected item scrolls above it

#### Scenario: Rebound action

- **WHEN** a board action is rebound in the active keymap
- **THEN** the hint uses the new binding for that action

#### Scenario: Narrow board

- **WHEN** the board is narrower than its hint text
- **THEN** the hint clips cleanly on its reserved row without overwriting the border or item content

### Requirement: Single expanded board item

The TUI board SHALL behave as an accordion. Enter on a collapsed item SHALL expand it, collapse any previously expanded item, and acknowledge the expanded revision as read for human-facing kinds. Enter on the expanded item SHALL collapse it. Cursor movement SHALL NOT change expansion. Refreshes SHALL preserve the expanded item by id while it remains visible. When it leaves the visible list, nothing SHALL remain expanded.

#### Scenario: Expand a different item

- **WHEN** item A is expanded and Aaron presses Enter on collapsed item B
- **THEN** only B is expanded and its displayed revision is marked read

#### Scenario: Collapse the expanded item

- **WHEN** Aaron presses Enter on the expanded item
- **THEN** no item is expanded

#### Scenario: Move without expanding

- **WHEN** Aaron moves the cursor with j/k or arrow keys
- **THEN** the expanded item remains unchanged

#### Scenario: Refresh retains expansion

- **WHEN** the board refreshes and the expanded item still exists
- **THEN** the same item remains expanded by id even if its content or order changes

#### Scenario: Expanded item disappears

- **WHEN** the expanded item leaves the visible list during refresh
- **THEN** no item is expanded, including if that id later returns

### Requirement: Human-directed board capture

The system SHALL ship a builtin `hera-remind-me` skill that Aaron invokes to have the current agent put an item from the conversation on its coordinator's board. With argument text the agent SHALL capture what the text names; without it the agent SHALL capture the most recent actionable follow-up from the conversation. The item SHALL have a one-line subject and a body that states the action, its trigger condition, its rationale and any concrete references. Its kind SHALL be `task` for team-owned work, `todo` for an Aaron-owned story including a choice he can revisit later, `action` with blocking false for a deferred step Aaron must perform, `action` with blocking true when Aaron must act to unblock work now, `decision` for a human choice requested now, and `fyi` for information only. Trigger text, pending readiness and any exact human step SHALL use the corresponding typed fields. The board kind `todo` SHALL remain separate from the Things 3 backend.

A coordinator SHALL list its open items first and update an existing item that already covers the same follow-up instead of posting a duplicate. A worker or freelance agent SHALL NOT call board tools; it SHALL relay the item to its coordinator with `hera_send` and ask the coordinator to post it. An agent with no Hera binding SHALL report that no board exists in this session and SHALL NOT post or send anything. The skill SHALL NOT change board ownership or authorization.

#### Scenario: Coordinator captures a release follow-up

- **WHEN** a coordinator has just said "when we release, bump the service worker version" and Aaron runs `/hera-remind-me`
- **THEN** a new open `task` item exists on that coordinator's board whose subject names the follow-up and whose body includes the release trigger and the follow-up step

#### Scenario: Existing item covers the follow-up

- **WHEN** the coordinator's board already has an open item for the same follow-up and Aaron runs `/hera-remind-me` for it
- **THEN** the existing item is updated with the newer information and no second item is posted

#### Scenario: Worker relays to its coordinator

- **WHEN** Aaron runs `/hera-remind-me` in a worker session
- **THEN** the worker sends its coordinator a Hera message containing the proposed subject, kind, metadata and body with a request to post it, and makes no board tool call

#### Scenario: Plain task has no board

- **WHEN** Aaron runs `/hera-remind-me` in a task with no Hera binding
- **THEN** the agent says there is no board for this session and nothing is posted or sent

### Requirement: Typed board action and todo metadata

Board items SHALL accept kind `action` for a step only Aaron can perform and kind `todo` for an Aaron-owned follow-up, including a choice he can revisit later. Decisions and FYIs SHALL retain their behavior. Top-level fields SHALL be `blocking` (boolean), `trigger` (text up to 1024 UTF-8 bytes), `trigger_pending` (boolean) and `command` (exact copyable text up to 16 KiB). Blocking and command SHALL be action-only; trigger and trigger_pending SHALL be action/todo-only. Decision structure SHALL remain decision-only. Action posts SHALL explicitly specify blocking. Pending triggers SHALL require nonempty trigger text and SHALL NOT be blocking. Empty strings SHALL clear optional text; nonempty whitespace-only text SHALL be invalid. Omitted update fields SHALL preserve values, except values incompatible with a changed kind SHALL clear. A trigger on post SHALL default to pending unless readiness is explicitly supplied; without a trigger it SHALL default ready. Material metadata edits SHALL mark unread and identical edits SHALL preserve read state. A readiness-only trigger_pending update SHALL mark unread and emit the normal update event without advancing updated_at, because it does not change authored response content. Authored kind, subject, body, structure, blocking, trigger text and command changes SHALL advance the response revision. Read acknowledgment and listing/reordering SHALL leave revisions stable. Agent post/update/list tools SHALL advertise and decode all fields consistently, list SHALL accept an optional kind filter, and REST SHALL expose the same stored metadata. Only existing coordinator authorization SHALL permit agent mutations.

#### Scenario: Blocking command

- **WHEN** a coordinator posts an action with blocking true and an exact command
- **THEN** the stored/listed item retains the exact command as data and no process executes it

#### Scenario: Deferred trigger

- **WHEN** a coordinator posts a todo with trigger “after 1.42 ships” and no readiness override
- **THEN** it is stored pending until the coordinator explicitly updates trigger_pending to false

#### Scenario: Invalid combinations and safe updates

- **WHEN** a coordinator supplies blocking on a todo, a pending blocking action or decision options on an action
- **THEN** the request is invalid without writing; valid omitted metadata updates preserve existing values and changing kind clears incompatible values

#### Scenario: Migration preserves dependent data

- **WHEN** an existing database upgrades to support action and todo metadata
- **THEN** IDs, existing row values, decision structures, approvals and response receipts remain intact, metadata has neutral defaults, foreign keys remain enforced and reopening is idempotent

#### Scenario: Readiness preserves queued completion

- **WHEN** only trigger_pending changes after Aaron queues Done on an action or todo
- **THEN** the item becomes unread and its update is published, its authored revision remains stable, and Done plus identical receipt replay are accepted; an authored step edit still conflicts

### Requirement: Durable action and board todo completion

An action SHALL resolve as `done` with optional note. A board todo SHALL resolve as `done` or `dropped` with optional note. Before start either Aaron or its coordinator can resolve it. After start its coordinator owns final resolution. Resolution SHALL store outcome in resolution_choice, resolver and note, atomically enqueue a durable coordinator notice and publish an event only after commit. Human operations SHALL require expected revision, use idempotent action receipts and reject incompatible outcomes/kinds. Agent resolution SHALL default to done for these kinds and accept an explicit dropped outcome only for board todos. Read/acknowledgment SHALL NOT complete either kind, and no UI SHALL execute commands. Existing decision/FYI resolution and notice semantics SHALL remain unchanged.

#### Scenario: Human completion survives delivery loss

- **WHEN** Aaron marks an action done, the transaction commits and the HTTP response or live notice delivery is lost
- **THEN** the optional note and done outcome persist, retry replays the same receipt and exactly one notice remains deliverable

#### Scenario: Team work dropped

- **WHEN** Aaron or its coordinator resolves an older board todo for team work as dropped
- **THEN** it resolves with dropped outcome and its notice distinguishes dropped from done

#### Scenario: Invalid or stale completion

- **WHEN** Aaron attempts dropped on an action or completes a stale revision
- **THEN** the operation returns invalid or conflict without changing the item or sending a completion notice

### Requirement: Action and board todo controls

The TUI and SPA board SHALL label Decisions, FYIs, Actions and Todos in their respective tabs and show action blocking state, trigger/readiness and exact copyable step. The TUI SHALL provide a rebindable universal clear action (hera_board.dismiss, default x): dismiss FYIs and decisions, resolve actions and unstarted board todos as done, and retain the resident approval review-and-deny flow. No separate hera_board.done action SHALL exist. On human-facing tabs, the default d binding SHALL defer or restore the selected item and D SHALL show or hide deferred entries. The focused TUI board SHALL expose a rebindable Start it action (default s) on unstarted todos and indicate the started state. Dropping an unstarted board todo SHALL remain available on the web Decide page. A copy action SHALL copy the exact command/step. Optional completion notes SHALL be available in the browser completion UI. Keymap help and Reference documentation SHALL describe the new controls. Coordinator orientation, board tools and builtin Hera/remind-me guidance SHALL distinguish concrete human steps, Aaron-owned follow-ups, team-owned Tasks, choices requested now and FYIs, including explicit trigger updates and the Things naming distinction. New operations SHALL log success, failure and skipped/stale work without command contents.

#### Scenario: One-key done

- **WHEN** Aaron presses x on the selected action or board todo
- **THEN** the exact visible revision resolves done without requiring a note and the coordinator receives its durable completion notice

#### Scenario: Copy human step

- **WHEN** Aaron invokes Copy on an action's command
- **THEN** the exact stored text is copied without execution

#### Scenario: Guidance classifies reminders

- **WHEN** a coordinator captures future team work, a story Aaron wants to revisit later, or a later command Aaron must run
- **THEN** guidance selects Task, Todo or later Action respectively, with typed trigger data for human-facing kinds where applicable

#### Scenario: Clear informational and decision items

- **WHEN** Aaron presses x on a selected FYI or decision
- **THEN** existing dismissal semantics remain, including silent FYI dismissal and the durable decision notice

#### Scenario: Deny resident call

- **WHEN** Aaron presses x on a resident approval call
- **THEN** the existing review and explicit denial flow remains and generic dismissal/completion is not invoked

#### Scenario: Separate done key removed

- **WHEN** Aaron presses d with default bindings on any board item
- **THEN** no board completion or dismissal occurs

#### Scenario: Browser todo dropping retained

- **WHEN** Aaron needs to drop rather than complete a todo
- **THEN** web Decide still offers Dropped while TUI x records done

### Requirement: Human board deferral

Every open human-facing board item, including decision, fyi, action, todo and resident approval items, SHALL support a reversible human-owned `deferred_at` timestamp through a revision-checked REST mutation. Coordinator MCP tools SHALL NOT set or clear deferral; their list output SHALL expose it. Deferral SHALL preserve read state and authored `updated_at`, and repeated identical operations SHALL be idempotent. Deferred items SHALL remain ordinarily resolvable. Material coordinator updates SHALL retain deferral and mark the item unread normally.

#### Scenario: Defer and restore every kind

- **WHEN** Aaron defers an open item of any human-facing kind then restores it
- **THEN** its timestamp is set then cleared without changing its read state, authored revision or resolution state

#### Scenario: Stale deferral

- **WHEN** Aaron defers a revision that the coordinator has since changed
- **THEN** REST returns a conflict and the item is unchanged

#### Scenario: Update while deferred

- **WHEN** the coordinator materially updates a read deferred item
- **THEN** it remains deferred and becomes unread, and coordinator list output includes its deferral timestamp

### Requirement: Deferred board visibility and attention

Deferred items SHALL NOT contribute to human attention, unread counts or board needs-input rollups. TUI and web boards SHALL hide them by default and provide show/hide controls with an open deferred count. Each human-facing item SHALL offer defer/restore, and shown deferred items SHALL retain visible unread state. The Decide page SHALL exclude deferred items from its default review list. Any read-only macOS board rendering SHALL hide deferred items. In Decisions, FYIs, Actions and Todos, the label “deferred” SHALL refer only to the human flag and trigger/readiness labels SHALL use “later.” The Tasks label Deferred SHALL denote a coordinator-authored work state.

Deferring an item in Decide SHALL clear its queued answer or action while preserving written notes and annotations, so a hidden item is not accidentally submitted in the current response round.

#### Scenario: Hidden unread item

- **WHEN** Aaron defers an unread blocking action
- **THEN** it disappears from the default board and attention summaries, and the deferred count increases

#### Scenario: Show deferred

- **WHEN** Aaron toggles deferred visibility in the TUI or web board
- **THEN** deferred entries appear with defer state and unread markers, and another toggle hides them

#### Scenario: Resolve deferred item

- **WHEN** an item is resolved while deferred
- **THEN** it leaves the open deferred count and normal resolution semantics remain intact

#### Scenario: Defer a queued response

- **WHEN** Aaron queues Done or an answer and then defers that item in Decide
- **THEN** the item stays open and leaves the response queue while its written feedback is retained
