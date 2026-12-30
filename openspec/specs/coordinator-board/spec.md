# Coordinator board specification

## Purpose

Keep coordinator-curated human decisions and FYIs durable, current and visible across session recycles, with safe TUI reply composition and a shared REST surface.
## Requirements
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

### Requirement: Predictable Hera presentation

The default-on coordinator-board setting SHALL enable mailbox icons for unread coordinator items and landing on board when unread items exist at selection time. With the setting off the existing landing and icon behavior SHALL be restored. The lower details region SHALL toggle board/plan with p and SHALL NOT switch automatically during refresh. Cmd+Right SHALL use the details focus ladder. REST SHALL expose role-scoped items and per-coordinator unread counts independently of this setting.

#### Scenario: Refresh preserves view

- **WHEN** an unread item arrives while Aaron views a selected coordinator's plan
- **THEN** the plan remains visible until p or a new selection

#### Scenario: Default and disabled landing

- **WHEN** Aaron selects a coordinator with unread items
- **THEN** the board appears and the mailbox glyph shows if the setting is enabled, otherwise the existing plan and coordinator glyph remain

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

The TUI SHALL reserve the bottom interior rows of every visible board for muted hints, including empty boards, using as many rows as the complete hints need while leaving room for the tabs and at least five content rows (a short board keeps one hint row). Unfocused coordinator boards SHALL show `⌘→ open board · p plan`. Focused boards SHALL include Show finished on every tab and every item control applicable to the tab. Rebindable labels SHALL come from the active keymap. Structural focus, Enter and back labels SHALL reflect the actual fixed keys. The Tasks hint SHALL omit clear, defer and deferred-visibility controls and continue to show tab, movement, expansion and browser controls where available. Items SHALL scroll above the hints. Narrow panes SHALL wrap whole hints onto further rows within the available cells.

#### Scenario: Unfocused and empty board

- **WHEN** the coordinator board is visible without focus, including with no open items
- **THEN** the bottom interior row shows the muted open-board and plan hint

#### Scenario: Focused board with many items

- **WHEN** focus enters a coordinator board whose items exceed its height
- **THEN** the hint rows offer Show finished alongside the existing board actions applicable to the tab while the selected item scrolls above them

#### Scenario: Rebound action

- **WHEN** a board action is rebound in the active keymap
- **THEN** the hint uses the new binding for that action

#### Scenario: Narrow board

- **WHEN** the board is narrower than its hint text
- **THEN** whole hints wrap onto further rows without overwriting the border or item content

### Requirement: Orange unread mailbox glyph

The TUI SHALL color only the unread coordinator mailbox glyph with the existing orange theme color, preserving the row's other style attributes on selected rows. Normal coordinator icons and surrounding text SHALL retain their existing styles. This SHALL apply to orchestrator headers and bridging sub-coordinator rows.

#### Scenario: Unread mailbox on normal and selected rows

- **WHEN** a coordinator has unread board items with the board setting enabled
- **THEN** its mailbox glyph is orange on both normal and selected rail rows and the surrounding text keeps its row style

#### Scenario: Normal coordinator marker

- **WHEN** the coordinator has no unread items or the board setting is disabled
- **THEN** its normal coordinator icon keeps its existing style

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

### Requirement: Scroll expanded board content

The TUI coordinator board SHALL scroll its rendered headers and bodies by three lines per mouse-wheel notch over its visible rectangle, even when another pane has keyboard focus. The offset SHALL clamp between zero and the final content viewport, reserving borders and the hint row. Wheel scrolling SHALL preserve keyboard focus, selection and expansion, and SHALL NOT affect the board when the pointer is over the roster or another pane. PgUp/PgDn SHALL continue to scroll a focused board. Selection navigation and Enter toggling SHALL bring the selected header into view.

#### Scenario: Read a tall expanded item

- **WHEN** Aaron expands a body taller than the board viewport and wheels down over the board
- **THEN** previously hidden body lines become visible, including the final line at the bottom clamp
- **AND** wheeling up returns to the first header without overscrolling

#### Scenario: Wheel without board focus

- **WHEN** the coordinator terminal or rail has keyboard focus and Aaron wheels over the board
- **THEN** board content scrolls and keyboard focus remains on its existing pane

#### Scenario: Pointer outside board

- **WHEN** Aaron wheels over the roster above the board
- **THEN** the board offset remains unchanged

#### Scenario: Keyboard and selection after scrolling

- **WHEN** Aaron uses PgUp/PgDn in the focused board and then navigates to another item or toggles expansion
- **THEN** page scrolling reads the body and subsequent selection or expansion reveals the selected header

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

### Requirement: Structured board decisions

A `decision` board item MAY carry structured decision data: two to four options, each with an id of ASCII letters, digits and hyphens starting with a letter or digit (at most 40 characters, unique within the item by exact match, never `other` in any letter case), a label (required, at most 80 characters), and a summary, upside and downside (each at most 400 characters); an optional `recommended` option id naming one of the options; and an optional `reason` (at most 400 characters). The item's `body` SHALL serve as the situation text. Structured data SHALL be stored on the item, serialized to at most 16 KiB, and SHALL be rejected on `fyi` items, on resident-approval items, and when any rule above is violated. An item with no structured data SHALL behave exactly as before.

`hera_board_post` and `hera_board_update` SHALL accept `options`, `recommended` and `reason`. `hera_board_update` SHALL keep the stored structured data when `options` is omitted and SHALL clear it when `options` is an empty array. A change to the structured data SHALL be a material edit: it marks the item unread and bumps `updated_at`; an identical resubmission SHALL preserve read state and `updated_at`. `hera_board_list`, the roster board REST route and the TUI SHALL return the structured data and, for resolved items, the recorded `resolution_choice`.

#### Scenario: Post a structured decision

- **WHEN** a coordinator posts a `decision` with three valid options and a recommended id
- **THEN** the item is stored with that structure and is returned unchanged by `hera_board_list`

#### Scenario: Plain decision unaffected

- **WHEN** a coordinator posts a `decision` with no options
- **THEN** the item behaves as a plain decision: `r` reply, `x` dismissal and Enter expansion are unchanged

#### Scenario: Invalid structure rejected

- **WHEN** a post supplies one option, five options, a duplicate id, the id `other` in any letter case, a `recommended` id that names no option, or options on a `fyi` item
- **THEN** the call is rejected and no item is created or changed

#### Scenario: Body-only update keeps options

- **WHEN** a coordinator updates a structured item's body and omits `options`
- **THEN** the options, recommendation and reason are retained and the item is marked unread

#### Scenario: Clearing options

- **WHEN** a coordinator updates a structured item with `options: []`
- **THEN** the item becomes a plain decision

#### Scenario: Structure change is a material edit

- **WHEN** a coordinator changes only an option's downside text on a read item
- **THEN** the item becomes unread and its `updated_at` advances

#### Scenario: Uppercase option ids

- **WHEN** a coordinator posts a `decision` with the option ids `A` and `B` and `recommended` `A`
- **THEN** Argus accepts the ids and sends them to Takk unchanged, and a Takk that refuses them has its reason returned to the caller

### Requirement: Structured decision rendering in the TUI board

The TUI board SHALL render a structured decision's expanded view as its body, a blank line, an Options list in which each option shows its label (marking the recommended option) with Upside and Downside sub-bullets, and a Recommendation line carrying the reason. This content SHALL pass through the same wrapping, bold and bullet rendering as any body. Collapsed headers, Enter expansion, `r` reply and `x` dismissal SHALL be unchanged for structured and plain items.

#### Scenario: Expanded structured decision

- **WHEN** Aaron expands a structured decision
- **THEN** he sees the situation, each option with its upside and downside, which option is recommended, and the reason, all wrapped inside the panel

#### Scenario: Reply on a structured decision

- **WHEN** Aaron presses `r` on a structured decision
- **THEN** the coordinator composer receives the plain `Re: <subject> (#id)` prefix exactly as for a plain item

### Requirement: Durable human FYI actions

Human FYI dismissal SHALL resolve the item with `resolved_by=human`, empty resolution choice and note, and advanced `updated_at`, without creating any coordinator notice, matching TUI `x`. A human comment SHALL leave the FYI open with unchanged read state and item revision, store its full note durably and enqueue feedback through the existing board-notice outbox. Comment and dismiss SHALL atomically store the note, resolve by human with empty choice and the note as resolution note, advance `updated_at` and enqueue feedback. Successful actions SHALL have durable receipts keyed by owning role and client action ID, retaining original payload fingerprint, outcome and any full comment up to 4 KiB across restarts/recycles. Receipts SHALL remain retrievable for the lifetime of the board history; identical retries SHALL return the stored result without a duplicate mutation or notice, and changed-payload reuse SHALL be invalid.

An FYI comment or comment-and-dismiss SHALL also accept annotations in addition to or instead of a general note. Full annotations SHALL be stored with the existing durable receipt and payload fingerprint. Dismiss-only SHALL reject annotations rather than silently discard them; page submission SHALL use comment-and-dismiss when feedback accompanies dismissal.
#### Scenario: Annotated FYI receipt

- **WHEN** an FYI annotation without a general note is submitted as Comment
- **THEN** full type/range/quote/comment entries persist in the receipt and the FYI stays open

#### Scenario: Silent FYI dismissal

- **WHEN** Aaron dismisses an open FYI from the page or TUI
- **THEN** it is resolved by human and no dropped or comment message is queued

#### Scenario: Comment only

- **WHEN** Aaron comments on an FYI
- **THEN** full feedback is durably recorded and queued for its coordinator while the FYI stays open with unchanged read/revision state

#### Scenario: Combined action rolls back

- **WHEN** committing a comment-and-dismiss transaction fails
- **THEN** neither resolution, receipt nor notice commits

#### Scenario: Idempotent comment

- **WHEN** an identical successful comment action is retried after a lost response or restart
- **THEN** its original result is returned and exactly one full comment and one original notice exist

### Requirement: FYI comment summaries in the board-notice outbox

A successful FYI batch containing new comments SHALL atomically create exactly one self-addressed summary for the owning coordinator through the existing board-notice outbox, attributed `Aaron (board)`. It SHALL list commented item IDs/subjects/notes in ID order, explicitly distinguishing open commented items from comment-and-dismiss items already resolved, followed by that coordinator's remaining open decision and FYI IDs. Silent dismissals SHALL NOT appear as feedback entries or generate notices, though their state SHALL be reflected in remaining-open IDs when a comment notice is produced. A batch with no new comments SHALL enqueue no notice. Summary size SHALL stay within 64 KiB using evenly budgeted notes, preserving full notes in action receipts; shortened notes SHALL end with a pointer naming role ID and action ID. An authenticated `GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id}` SHALL return the successful receipt and full comment to master/device clients and return 404 for an unknown receipt. Argus scope tokens SHALL receive 403. A Takk browser session cookie SHALL grant no access to this Argus route. This read route SHALL be documented for coordinator recovery through the authenticated API proxy. Delivery SHALL be durable and exactly once even when no binding exists at commit, and SHALL never also create a dropped notice.

The same existing summary SHALL include each annotation as a type, quoted selection and any comment; no separate annotation notice SHALL be sent. Notes and annotation entries SHALL share the 64 KiB summary budget, with a role/action receipt pointer for every shortened or omitted entry. Full stored annotation feedback SHALL be included in the privileged receipt response.

#### Scenario: Large annotation summary

- **WHEN** sixteen FYI actions each carry twenty 4 KiB annotations
- **THEN** the single existing batch summary fits 64 KiB, identifies shortened/omitted feedback with receipt pointers and full feedback remains retrievable

#### Scenario: Mixed comments and dismissals

- **WHEN** a batch comments on one FYI, comments and dismisses another, and silently dismisses a third
- **THEN** one notice describes the first two with their different open/resolved states, no feedback entry describes the silent dismissal and remaining-open IDs reflect all committed changes

#### Scenario: Oversized combined notes

- **WHEN** sixteen comments each contain 4 KiB
- **THEN** full notes survive in receipts, the summary stays within 64 KiB and each shortened note points to its retrievable role/action receipt

#### Scenario: Coordinator unbound

- **WHEN** a comment commits while the coordinator has no binding
- **THEN** feedback remains in the outbox and is delivered once a binding exists without loss or duplication

### Requirement: Durable human decision annotations

Each stored annotation SHALL retain its type, stable ID, server-validated range offsets/context and quote preview. COMMENT requires a nonempty comment; DELETION may have an empty comment and denotes a removal suggestion, never a direct board edit. Summaries and full receipt recovery SHALL expose type, quote and any comment; no replacement text field SHALL exist because Replace is not supported. Coordinators SHALL address deletion suggestions as well as comments.

Annotation-bearing answers and all decision comments SHALL have durable receipts keyed by owning role and action ID, with normalized payload fingerprint, original revision, annotation IDs/types, range offsets/context, server-derived quote text and full comments retained for board-history lifetime. Decision comments SHALL leave the decision open with unchanged revision/read state. Receipt, resolution if any and one existing answer-route summary SHALL commit atomically through the board-notice outbox, attributed Aaron (board). Summaries SHALL distinguish comments still open from answers already resolved and include remaining open IDs of both kinds. Quotes SHALL be bounded to 512 UTF-8 bytes without splitting characters. Summary notes/annotations SHALL fit 64 KiB with receipt recovery pointers. Identical receipt replay SHALL precede current item checks and create no duplicate notices/events. Changed-payload ID reuse SHALL be invalid. New feedback on already-closed items SHALL be invalid rather than accepted as delivered. Resident approvals SHALL remain protected. Successful annotation feedback SHALL survive daemon restarts/coordinator recycles and pending notices SHALL deliver once binding exists.

#### Scenario: Atomic annotation response

- **WHEN** the process exits around receipt/notice commit
- **THEN** either neither commits or full receipt and pending single summary exist; delivery later occurs once

#### Scenario: Decision comment replay

- **WHEN** a successful comment is retried after restart and item revision change
- **THEN** the original receipt result returns and no new message or mutation occurs

#### Scenario: Closed elsewhere

- **WHEN** fresh annotation feedback targets an already-resolved decision
- **THEN** invalid reports undelivered feedback and no receipt/notice falsely confirms delivery

#### Scenario: Owner isolation

- **WHEN** a summary includes annotations from one coordinator batch
- **THEN** it contains no other coordinator board content

### Requirement: Typed board action and todo metadata

Board items SHALL accept kind `action` for a step only Aaron can perform and kind `todo` for an Aaron-owned follow-up, including a choice he can revisit later. Decisions and FYIs SHALL retain their behavior. Top-level fields SHALL be `blocking` (boolean), `trigger` (text up to 1024 UTF-8 bytes), `trigger_pending` (boolean) and `command` (exact copyable text up to 16 KiB). Blocking and command SHALL be action-only; trigger and trigger_pending SHALL be action/todo-only. Decision structure SHALL remain decision-only. Action posts SHALL explicitly specify blocking. Pending triggers SHALL require nonempty trigger text and SHALL NOT be blocking. Empty strings SHALL clear optional text; nonempty whitespace-only text SHALL be invalid. Omitted update fields SHALL preserve values, except values incompatible with a changed kind SHALL clear. A trigger on post SHALL default to pending unless readiness is explicitly supplied, except on a blocking action, where the trigger is a description and the item SHALL default ready; without a trigger it SHALL default ready. Material metadata edits SHALL mark unread and identical edits SHALL preserve read state. A readiness-only trigger_pending update SHALL mark unread and emit the normal update event without advancing updated_at, because it does not change authored response content. Authored kind, subject, body, structure, blocking, trigger text and command changes SHALL advance the response revision. Read acknowledgment and listing/reordering SHALL leave revisions stable. Agent post/update/list tools SHALL advertise and decode all fields consistently, list SHALL accept an optional kind filter, and REST SHALL expose the same stored metadata. Only existing coordinator authorization SHALL permit agent mutations.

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

#### Scenario: Trigger on a blocking action

- **WHEN** a coordinator posts an action with blocking true, a trigger and no readiness override
- **THEN** it is stored ready with the trigger text and asks for attention immediately

### Requirement: Quiet deferred work and blocking priority

The board SHALL order unresolved blocking actions first, existing decisions/FYIs and ready nonblocking actions second, and pending items plus all board todos last, using ascending id within each band. Existing decisions/FYIs SHALL keep their relative order. Pending-trigger items and every board todo SHALL remain listable and visible unless human-deferred with their trigger/readiness but SHALL NOT contribute to human-attention unread counts, mailbox badges, automatic board landing or needs-input jumps. Coordinator recovery SHALL include their ids, kinds and readiness. Coordinators SHALL verify triggers explicitly; the system SHALL NOT infer readiness from prose or automatically schedule work. Ready actions SHALL retain ordinary unread behavior.

#### Scenario: Blocking beats freshness and read state

- **WHEN** a read blocking action and a newer unread decision exist
- **THEN** the blocking action is displayed first while the decision retains its existing unread behavior

#### Scenario: Quiet future work

- **WHEN** the only unread items are pending actions and board todos
- **THEN** all items stay visible but the coordinator has no human-attention unread badge or board-only jump target

#### Scenario: Human step becomes urgent

- **WHEN** a coordinator verifies a later action's trigger and updates it to trigger_pending false and blocking true on an item that is not human-deferred
- **THEN** the material edit is unread, contributes to attention and sorts first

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

### Requirement: Durable board todo start

Aaron SHALL be able to start an open, unstarted todo via the human board action batch using `action: "start"` and an optional note. The action SHALL record `started_at`, advance `updated_at`, and atomically store a `started` action receipt and a durable notice to the owning coordinator through the board completion feedback path. It SHALL publish the normal board update after commit. The todo SHALL remain open, quiet and listable with its started timestamp until resolved. Existing deferral and trigger metadata SHALL be preserved. Coordinators SHALL be able to identify started work in board recovery and SHALL finalize it as done or dropped. A started todo's kind SHALL remain todo.

#### Scenario: Approve work

- **WHEN** Aaron starts a todo at the current revision
- **THEN** the board displays it as Started and the owning coordinator's inbox contains “Aaron said start todo #N”

#### Scenario: Retry and close

- **WHEN** the identical start action is retried after the coordinator marks it done or dropped
- **THEN** its original receipt is returned without a second start notice or reopening the item

#### Scenario: Reject invalid or stale start

- **WHEN** the action targets a non-todo, a stale revision, or a todo already started or resolved
- **THEN** it cannot create a new approval or notice

### Requirement: Task-owned board creation

An active ordinary Argus task with neither a team binding nor a solo board SHALL create its solo orchestrator, coordinator-kind role, live owner binding, and first item atomically on its first valid `hera_board_post`, including a `task` item and an explicit `scope=task` post. The board SHALL be unique to the task and share the normal item kinds, metadata, authorization by owner, and board semantics.

#### Scenario: Concurrent first posts

- **WHEN** two valid posts race from the same eligible task
- **THEN** both items belong to the same single task board and live binding

#### Scenario: Calls before creation

- **WHEN** an eligible task with no board lists, updates, resolves, or makes an invalid post
- **THEN** list returns empty, update/resolve report item-not-found, an invalid post reports validation failure, and no board is created

#### Scenario: No fallback for team tools or targets

- **WHEN** a worker or freelancer lacking a task board calls a board tool, or a caller explicitly targets a nonexistent orchestrator
- **THEN** the existing failure behavior applies and the call creates no board

### Requirement: Task board lifecycle and recovery

A solo task board SHALL follow its owner's archive, restore, and deletion. Archival SHALL close open decisions, actions, todos, and Tasks as dropped with a task-archive note, close open FYIs without forwarding, hide the board, and end the binding atomically with task archive. Archive SHALL create no notice for this cleanup. Restoring the task SHALL reactivate the same board with resolved history and earlier committed notices, without reopening items. Deleting or pruning the owner SHALL remove the entire board and its dependent records in the same transaction. These rules also apply after the owner joins a team as a worker or freelancer. On promotion to coordinator, normal coordinator board lifecycle rules SHALL take over.

#### Scenario: Archive races a board request

- **WHEN** a solo board request races the archive of its owner
- **THEN** the request either commits before archive or is rejected after archive, leaving no open items after archive and creating no post-archive notice

#### Scenario: Restore archived task

- **WHEN** an archived task is restored
- **THEN** its board has the same identity, resolved items and receipts, and previous committed notices are available again

#### Scenario: Hard deletion

- **WHEN** the task is deleted directly or pruned
- **THEN** no solo orchestrator, role, binding, board item, notice, or dependent receipt survives

#### Scenario: Recovery

- **WHEN** the agent recovers an active task with an existing solo board
- **THEN** board recovery includes open item IDs and subjects without marking anything read and gives task-specific guidance

### Requirement: Shared terminal board presentation

The TUI SHALL render task and coordinator boards through the same terminal component. An expanded coordinator board SHALL share the right rail below coordinator details. An open board SHALL remain beside the coordinator terminal in focus mode when the expanded and focus display preference is enabled and the terminal has room. The component SHALL use cell-rendered rounded borders and an animated border and tinted ring for the selected card. Tab count pills, the standalone task board title count pill, and the Plan title count pill SHALL use solid theme blue with plain-cell fallback for pill caps. When the coordinator Board is visible, its title SHALL show a positive attention count as plain text in the normal title style with a space after the Board label. Each tab label and count SHALL be separated by at least one cell when shown together. The title count SHALL include unresolved, nondeferred decisions, FYIs and ready actions, regardless of whether they have been read. A zero attention count SHALL omit the title count. The terminal board SHALL omit the context meter and the status bar SHALL omit the board chip. Existing coordinator controls and Decide response handling SHALL remain available.

#### Scenario: Open either board in the TUI

- **WHEN** Aaron opens a task or coordinator board in the expanded layout
- **THEN** the same board component appears below the corresponding details in the right rail, with colors and borders rendered in terminal cells

#### Scenario: Read a decision without resolving it

- **WHEN** an open attention item is marked read
- **THEN** the board title still includes the item in its count until the item is resolved or deferred

#### Scenario: Toggle the coordinator Plan and Board

- **WHEN** the operator switches between Plan and Board with open attention items
- **THEN** the Plan title shows the attention count in a blue pill and the Board title shows the same count in the normal title style

#### Scenario: Switch to an empty Plan in a narrow pane

- **WHEN** the Plan pane is shown in place of a board and the authoring hint cannot fit
- **THEN** the pane is titled Plan and the authoring hint is omitted

### Requirement: Task board todo approval

The shared terminal board and Decide SHALL expose Start it on eligible task-owned todos using the durable board todo start contract. The terminal task board SHALL honor the existing Hera board Start it binding while focused. Approval SHALL notify the owning task agent, preserve the todo as open with its started timestamp, and allow the owner to close the todo as done or dropped.

#### Scenario: Start task-owned work

- **WHEN** Aaron starts an eligible todo from the task's terminal board or Decide
- **THEN** the same todo displays as Started and the owning task agent receives the durable notice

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

### Requirement: TUI board footers fit complete hints

The shared coordinator and task board footer SHALL wrap complete hints onto further rows of its interior terminal cell width and SHALL never split a hint. A hint wider than the interior SHALL be omitted. Separators SHALL appear only between hints on the same row. The footer SHALL omit the command-palette shortcut hint at every width. Settings → Appearance SHALL offer a local, persisted **Board palette context** toggle, off by default, that restores the task board's `Palette: Decide` label. Changes SHALL apply immediately. The label SHALL appear after the regular hints. The app-wide command palette binding and the direct board Decide binding SHALL remain available.

#### Scenario: A trailing hint overflows the focused board

- **WHEN** the board has 44 interior columns and a trailing footer hint does not fit on the current row
- **THEN** that hint appears whole on the next row

#### Scenario: A normal-width board has space for additional hints

- **WHEN** the task board is wide enough and the preference is off
- **THEN** it shows only the regular hints

#### Scenario: Enable the palette context label

- **WHEN** the user enables Board palette context
- **THEN** the task board displays `Palette: Decide` after its regular hints immediately
- **AND** the preference persists when the user restarts the TUI

### Requirement: Numbered decision answers on focused TUI boards

The local TUI SHALL support configurable board shortcuts defaulting to `1`–`9` for selecting the corresponding structured option on an open decision. The shortcuts SHALL operate on the selected item in the focused coordinator or task Board. The TUI SHALL use the existing decision answer transaction with the option ID and displayed item revision.

#### Scenario: Answer a selected decision

- **WHEN** a focused local board has an open structured decision selected and the operator presses the binding for an available option
- **THEN** the TUI submits that option whether the decision is expanded or collapsed and briefly confirms a successful answer in the status bar

#### Scenario: Ineligible shortcut

- **WHEN** the bound option position is out of range, the selection is missing, resolved, lacks structured options, or is a different kind of item
- **THEN** the TUI logs the skipped action without changing the board

#### Scenario: Remote board

- **WHEN** the remote TUI handles a decision option shortcut
- **THEN** the shortcut remains inert like the Decide launcher

#### Scenario: Shortcut discovery

- **WHEN** a focused local board has an open decision with structured options selected
- **THEN** the footer shows the pick hint when the full hint fits, and the help overlay lists the configured bindings

### Requirement: Resolved items on terminal board tabs

On terminal Decisions, FYIs, Actions and Todos tabs, the Show finished binding SHALL toggle the selected kind's resolved history below open items. History SHALL be hidden by default and SHALL remain visible in compact layouts when enabled. Toggling history SHALL preserve open counts and open selection.

#### Scenario: Reveal and hide a resolved item

- **WHEN** the operator toggles Show finished on a terminal board tab
- **THEN** eligible resolved rows appear below open rows, and toggling again hides them

### Requirement: Agents can read the board's kinds

The MCP tool `hera_board_kinds` SHALL return the kinds that are on for the caller's board, read live from Takk: for each, the key to pass as `kind` (Argus's task kind appears as `task`), its label, the human's guidance and its authored fields. Kinds the human switched off or deleted SHALL be absent. A coordinator reads its own board; a caller without a board reads the installation-wide list. When the board is disabled the tool SHALL return the same "board disabled" error as the other board tools.

#### Scenario: Built-ins and a custom kind

- **WHEN** the human added a custom kind and an agent calls `hera_board_kinds`
- **THEN** the result lists the built-in kinds, `task` and the custom kind with its guidance

#### Scenario: Switched-off kind

- **WHEN** a kind is turned off
- **THEN** `hera_board_kinds` omits it

#### Scenario: Board disabled

- **WHEN** `[board] enabled = false` and an agent calls `hera_board_kinds`
- **THEN** the call fails with the disabled error

### Requirement: Board tools accept any enabled kind

`hera_board_post`, `hera_board_update` and `hera_board_list` SHALL accept the built-in kinds, `task` and any `namespace/name` kind. Takk SHALL decide whether the kind is on. When Takk rejects a kind as unknown, turned off or deleted, the agent SHALL receive Takk's reason.

#### Scenario: Post a custom kind

- **WHEN** a coordinator posts a custom kind that is on for its board
- **THEN** the item is stored in Takk with that kind and appears in `hera_board_list`

#### Scenario: Rejected kind

- **WHEN** a coordinator posts a kind that is not on
- **THEN** the call fails with Takk's explanation of why

### Requirement: Orientation carries the board's kinds

Hera coordinator, sub-coordinator and worker orientation prefixes SHALL include a "Board kinds" section listing the enabled kinds with their guidance, read from Takk when the orientation is built, and SHALL say the list is fixed at spawn and that `hera_board_kinds` is live. When the board is disabled, unavailable or has no kinds, the section SHALL be omitted without error and without a cached copy.

#### Scenario: Section present

- **WHEN** a worker is spawned while the board is available
- **THEN** its orientation ends with a Board kinds section naming each enabled kind

#### Scenario: Board off

- **WHEN** the board is disabled
- **THEN** the orientation has no Board kinds section

### Requirement: Task board owners remain ordinary tasks

A task whose only live Hera binding belongs to its own solo task board SHALL NOT count as Hera-managed. It SHALL remain in the Tasks list whether or not hide-Hera-managed is on, SHALL appear in the jump switcher's Tasks column, and SHALL keep its project grouping. Promotion to a team coordinator, or joining a team as a worker, SHALL follow the existing managed-task rules.

#### Scenario: First board post on a plain task

- **WHEN** an ordinary task posts its first board item while hide-Hera-managed is on
- **THEN** the task stays in the Tasks list in the same project group, and its board shows the new item

#### Scenario: Jump switcher

- **WHEN** the jump switcher opens after a plain task has created its board
- **THEN** the task appears in the Tasks column

#### Scenario: Promoted owner

- **WHEN** a task with a solo board is promoted to coordinate a team
- **THEN** the existing Hera-managed rules apply to it

### Requirement: Board validation errors name their cause

When Argus rejects a board request as invalid, the error returned to an agent tool SHALL name the offending field or condition and the rule it broke, and SHALL still identify as the board's invalid-request error. When Takk rejects a request as invalid and gives a message, Argus SHALL include that message whatever it is about. REST board routes SHALL keep their existing coded responses.

#### Scenario: Argus rejects an option id

- **WHEN** a coordinator posts a decision with the option id `not ok`
- **THEN** the error names the option id, the value and the allowed form

#### Scenario: Takk rejects for a reason unrelated to kinds

- **WHEN** Takk answers a board write with code `invalid` and a message about the body
- **THEN** the agent receives that message

#### Scenario: Takk gives no reason

- **WHEN** Takk answers a board write with code `invalid` and an empty message
- **THEN** the error names the operation Takk refused

### Requirement: Board formatting guidance

The builtin `hera` skill SHALL state which Markdown Decide renders in board items, the main constructs it does not, and that code, globs, paths with symbols and Windows paths or regexes go in backticks. The builtin `hera-remind-me` skill SHALL carry the backtick rule. Both SHALL keep bodies short, with formatting optional.

#### Scenario: Agent writes a board body

- **WHEN** an agent loads the `hera` skill before posting
- **THEN** it learns what renders and that the TUI board shows anything beyond bold and lists as typed

### Requirement: Send back notice

The agent notice for a send back SHALL state that the item was sent back and is NOT done, and SHALL include the note, annotations, image references and the next steps (rewrite, replace or resolve). For a todo it SHALL also say the todo was not started.

#### Scenario: Reason given only as an annotation
- **WHEN** the human sends an action back with an annotation and no note
- **THEN** the notice contains the quoted text and the comment

#### Scenario: A sent-back todo
- **WHEN** the human sends a todo back
- **THEN** the notice names the todo and says it was not started and not done

#### Scenario: Later comment on a sent-back action
- **WHEN** the human comments on a sent-back item
- **THEN** the notice says it is still sent back and does not say "still open"

### Requirement: Human send back

Argus SHALL accept `send_back` on an open action, or an open todo that is not started, when it carries a note or an annotation, and SHALL reject it without either. Clients SHALL show a sent-back item's state and reason and SHALL NOT offer Defer on it. The TUI SHALL offer Send back with a required reason. A sent-back todo SHALL still accept done, dropped, start and comment from the human. Clients SHALL NOT offer Dismiss on actions or todos.

#### Scenario: TUI send back without a reason
- **WHEN** the human submits the TUI send back form empty
- **THEN** nothing is sent

#### Scenario: A started todo
- **WHEN** the selected todo is started
- **THEN** the TUI does not offer Send back and Argus rejects the request

#### Scenario: The human says to go ahead after all
- **WHEN** the human selects Start it on a sent-back todo
- **THEN** it is started and no longer sent back

#### Scenario: macOS action row
- **WHEN** the macOS board shows an action
- **THEN** its menu has no Dismiss

### Requirement: One blocker rule

A board item SHALL be a blocker when its `blocking` field is true and it is not resolved, not deferred, not sent back, not a todo, not a Task and not of a kind defined as quiet. Read state and a pending trigger SHALL NOT change this. The daemon SHALL apply the rule once and every client SHALL use its result.

#### Scenario: Read but not dealt with

- **WHEN** a blocking action has been read and is still open
- **THEN** it is a blocker

#### Scenario: Not waiting on the person

- **WHEN** a blocking item is deferred, sent back or resolved
- **THEN** it is not a blocker

#### Scenario: Custom kinds

- **WHEN** items of a normal and a quiet custom kind both have `blocking` true
- **THEN** only the normal one is a blocker

### Requirement: Sent-back items are never treated as done

An action or a todo that the human sent back SHALL be treated the same way: not done (and, for a todo, not started) and waiting on the agent. Argus SHALL carry its state, reason, annotations and image count through its board projection, SHALL count it wherever it decides whether a board is empty, blocks an archive or matches a migration, SHALL exclude it from human attention, and SHALL NOT count it as an open action or todo.

#### Scenario: Board holds only a sent-back action
- **WHEN** a board's only unresolved item is sent back
- **THEN** the board is still listed and the item shows its sent-back reason

#### Scenario: Archive with a sent-back action
- **WHEN** a coordinator tries to archive a unit whose board holds a sent-back action
- **THEN** the archive is refused

#### Scenario: Forced archive closes it
- **WHEN** an archive job closes a sent-back action or todo
- **THEN** it is recorded as dropped, never done

#### Scenario: Per-board item counts
- **WHEN** a client reads a board holding a sent-back todo and an open todo
- **THEN** the todo count is one and both items are listed

### Requirement: Closing a sent-back item

An agent SHALL be able to withdraw a sent-back action or todo with outcome `dropped`, which does not record it as done. Resolving a sent-back action or todo without an outcome SHALL be rejected with a message naming the choices. A todo that was dismissed rather than dropped SHALL read as dropped.

#### Scenario: Resolve without an outcome
- **WHEN** an agent calls `hera_board_resolve` on a sent-back action or todo with no outcome
- **THEN** the call fails and the item stays sent back

#### Scenario: Dropped on an action that was not sent back
- **WHEN** an agent resolves an open action with outcome `dropped`
- **THEN** the call fails

