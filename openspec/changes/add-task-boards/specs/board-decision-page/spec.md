## MODIFIED Requirements

### Requirement: Scoped launch and session

The page SHALL read a launch ticket from the URL fragment, remove it from address bar/history with history.replaceState before any network request, exchange it once for a decision session and store the session only in sessionStorage. A new ticket SHALL supersede old stored context. TUI and phone SHALL receive the same rail-board session class: eight-hour absolute lifetime and access limited to board navigation and permitted board read/answer/FYI action endpoints for currently Decide-visible boards. A TUI role URL parameter SHALL choose initial selection, never restrict or grant authorization. The server SHALL recheck current board visibility on every request; hidden, archived, nuked, deleted, and non-board targets SHALL be denied. The page SHALL NOT read the PWA device credential. On expired/missing/rejected sessions it SHALL preserve drafts and Copy responses, offering Return to Argus for phone launches or press-o relaunch guidance for TUI launches. Neither ticket nor session SHALL appear in query strings, localStorage or logs.

#### Scenario: Fragment removed

- **WHEN** the page opens with a launch fragment
- **THEN** it removes the fragment before exchange and neither address bar nor history entry retains it

#### Scenario: TUI preselection is not a permission boundary

- **WHEN** o opens coordinator 12 and the user selects another visible coordinator
- **THEN** the same session may read and answer that visible board but no general API routes

#### Scenario: Visibility revoked

- **WHEN** a selected coordinator becomes hidden or archived after page load
- **THEN** further board requests are denied, choice-only drafts are dropped and written notes/annotations remain recoverable in a collapsed disclosure

#### Scenario: Expired session and reload

- **WHEN** the page reloads within its session lifetime
- **THEN** it reuses the stored session and drafts; if rejected, drafts and Copy responses remain with relaunch guidance

### Requirement: Round contents and layout

The page SHALL be one shared two-pane view: a desktop left board nav and one selected board in the main pane. The coordinator portion of the nav SHALL mirror the Hera rail’s visible coordinator membership, canonical parent nesting and traversal order, excluding archived, hidden or nuked coordinators/orchestrators and all plain workers. Only sub-coordinators SHALL appear as children. Rail-induced pinned/kanban ordering SHALL be preserved; kanban section headings/fold controls are an intentional presentation non-goal. Every visible board SHALL remain listed when empty, shown greyed out with no count labels and still selectable. Non-empty rows SHALL show small open counts for each populated kind, with accessible kind labels. The selection indicator SHALL remain distinct on greyed rows. Item counts SHALL NOT reorder or remove boards.

The main pane SHALL expose Decisions and FYIs tabs showing the selected board’s open counts, never aggregate tab counts. Open cards SHALL be ordered by item ID and resolved items omitted on initial load. An empty selected board SHALL show `Nothing open for <name>` in both tabs except for the transient confirmation after Submit. Both tabs SHALL stay available with zero counts. TUI launch SHALL select the requested visible coordinator even when empty; phone launch SHALL select the first non-empty board in nav order, or the first row if all are empty. With no visible boards the page SHALL show a whole-page empty state. Initial tab SHALL be Decisions unless only FYIs are open; a valid focus SHALL select the item’s tab and scroll/highlight it. Subsequent coordinator changes SHALL preserve the user-selected tab and all drafts/queued actions.

A structured decision SHALL render its subject as question, body as situation, selectable option cards with label, summary, Upside and Downside rows, Recommended pill/reason, dashed Something else card and optional note. A plain decision SHALL show subject, body and required note. The Decisions tab SHALL offer a take-recommendations button selecting only recommended undecided decisions on the selected board. FYIs SHALL render subject/body with the same safe text/link renderer, comment field and exclusive Comment, Dismiss, or Comment and dismiss pending action. Typing alone SHALL NOT queue an FYI action. Comment actions SHALL require non-whitespace notes. One persistent Review queued control and two submission controls, Submit and Submit & close, SHALL cover all queued actions across boards and tabs. Submission SHALL require at least one queued action and valid required notes for every queued card, including hidden tabs and unselected boards.

Review queued SHALL be explicit, contain only actually queued responses grouped by board owner, and use left-aligned content, one status line per item and small left-aligned action buttons. The footer SHALL omit cumulative confirmed counts, use correct singular board/coordinator labels, and disable submission when nothing is queued.

Saved annotations SHALL additionally queue feedback and satisfy comment content as defined by Queued annotation feedback; the original typing-only and answer-note rules remain for unsaved text and answers. FYI Dismiss with saved annotations SHALL be visibly Comment and dismiss. Annotation-only decision comments SHALL use the same global review/submit controls.

#### Scenario: Membership mirrors the rail

- **WHEN** Hera shows visible coordinators, a hidden coordinator, an archived coordinator and plain workers
- **THEN** the page lists the visible coordinators in rail order and excludes hidden/archived coordinators and worker roles

#### Scenario: Nested sub-coordinator

- **WHEN** a visible coordinator owns a sub-coordinator plus plain workers
- **THEN** the sub-coordinator is indented beneath its canonical parent and workers are absent

#### Scenario: Greyed empty row

- **WHEN** a coordinator has no open decisions or FYIs, including after its last item is dismissed
- **THEN** its nav row stays in place, greyed with no counts and still selectable, and either tab shows `Nothing open for <name>` outside the transient submit confirmation

#### Scenario: Entry selection

- **WHEN** TUI o targets an empty visible coordinator while another coordinator has open items
- **THEN** that empty coordinator is selected; a phone launch instead selects the first non-empty coordinator in rail order

#### Scenario: Selected-board counts

- **WHEN** the selected board has two decisions and one FYI, and another has three FYIs
- **THEN** tabs show Decisions (2) and FYIs (1), while each nav row shows only its own kind counts

#### Scenario: Something else needs a note

- **WHEN** Something else is selected with an empty note and the user changes coordinator
- **THEN** the draft is kept and global submission stays disabled until the note is supplied or the action is cleared

#### Scenario: Focused FYI

- **WHEN** TUI launch focuses an open FYI
- **THEN** its coordinator and FYIs tab are selected and the card is highlighted

#### Scenario: Empty roster

- **WHEN** no coordinator or task board is visible
- **THEN** the page shows an empty state without inventing a selectable board

### Requirement: One summary message to the coordinator

When an answer-route submission resolves at least one decision or accepts at least one new decision comment, the system SHALL write exactly one self-addressed board owner message atomically with those resolutions, delivered through the board-notice outbox and shown as `Aaron (board)`. It SHALL list resolved decisions in ID order with ID, subject, chosen option label (marking recommendation or Something else), note or none, and that board owner's remaining open IDs of both kinds. It SHALL state each answer is already resolved and each comment-only decision remains open. A submission accepting neither resolutions nor new comments SHALL write no message and SHALL NOT also write the human-dismissal dropped notice. Full answer notes up to 4 KiB SHALL remain on each item; summaries SHALL fit 64 KiB by evenly budgeting notes and ending shortened notes with `… [truncated — full note on board item #N; hera_board_list include_resolved=true]`. Notes within budget SHALL remain untouched. FYI batches SHALL follow the separate durable FYI comment contract, producing at most one FYI summary per board owner and no message for dismiss-only batches. No summary SHALL include another owner's board. All notices SHALL remain pending durably when no eligible live binding exists and deliver once one exists.

#### Scenario: One message for an answer round

- **WHEN** one coordinator's submission resolves four decisions
- **THEN** exactly one answer summary lists those answers and its remaining open decision and FYI IDs

#### Scenario: Atomic with resolution

- **WHEN** the process exits after commit but before delivery
- **THEN** resolutions and pending notice both exist and the notify tick delivers later

#### Scenario: No message when nothing resolved

- **WHEN** every decision answer conflicts
- **THEN** no answer summary is written

#### Scenario: Maximum-size notes

- **WHEN** sixteen answers each carry a 4 KiB note
- **THEN** full notes persist and the summary fits 64 KiB with full-note pointers on shortened notes

#### Scenario: Coordinator unbound

- **WHEN** an answer or comment commits without a live coordinator binding
- **THEN** the corresponding summary remains durable for later delivery

The existing summary SHALL include annotation type, quoted selection and comment under each owning item, with no additional annotation messages. General notes and annotation feedback SHALL share the 64 KiB budget; shortened or omitted annotation entries SHALL point to full durable response receipts by role and action ID. Full annotations SHALL persist with those receipts, including on resolved answers.

#### Scenario: Annotations share the response summary

- **WHEN** a role batch accepts annotated answers and annotation-only comments
- **THEN** one existing summary includes each quoted annotation, states which decisions stay open and creates no separate annotation messages

## ADDED Requirements

### Requirement: Task boards in Decide

Decide SHALL list active task-owned boards in a flat Tasks group after the coordinator rows on desktop and in the phone drawer. The heading SHALL be omitted when no task board is visible. Task rows and board headings SHALL show the current task name. They SHALL retain the existing per-kind counts, selection, drafts, queue, board controls, and attention rules. The navigation and mixed item responses SHALL identify task owners explicitly while retaining the role ID as the board key.

#### Scenario: Mixed team and task boards

- **WHEN** coordinator boards and task boards are visible
- **THEN** coordinators keep rail order and nesting, with task boards under Tasks in task-name order with a stable task-ID tie-breaker

#### Scenario: Task-only entry and attention

- **WHEN** the only board belongs to a task with an open decision, FYI, or ready action
- **THEN** Decide selects it and the shared attention total includes those items under the same rules as coordinator items

#### Scenario: Board owner renamed

- **WHEN** a visible task is renamed after posting an item
- **THEN** its current name appears when the page refreshes and its unsent drafts remain keyed to the same board

#### Scenario: Board owner becomes a coordinator

- **WHEN** a task with a selected board and a queued Decide draft successfully becomes a coordinator
- **THEN** the board moves from Tasks to the coordinator rows under the new team name, and selection and the queued draft remain attached to the same role and item IDs

#### Scenario: Archive invalidates an open page

- **WHEN** a task is archived or deleted while its board is selected
- **THEN** the board leaves the visible navigation and attention totals, and direct board access is denied under the existing session rules

#### Scenario: Solo answer reaches the agent

- **WHEN** Aaron answers a decision on a solo board
- **THEN** the task's existing Hera doorbell points to its task-scoped inbox, and that inbox contains the durable reply labelled `Aaron (board)`
