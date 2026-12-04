## MODIFIED Requirements

### Requirement: Round contents and layout

The page SHALL be one shared two-pane view: a desktop left board nav and one selected board in the main pane. The coordinator portion of the nav SHALL mirror the Hera rail’s visible coordinator membership, canonical parent nesting and traversal order, excluding archived, hidden or nuked coordinators/orchestrators and all plain workers. Only sub-coordinators SHALL appear as children. Rail-induced pinned/kanban ordering SHALL be preserved; kanban section headings/fold controls are an intentional presentation non-goal. The rail SHALL omit boards with zero unresolved items, except for the selected board. Deferred items SHALL count for rail membership so they remain reachable. Empty ancestors of listed boards SHALL appear as nonselectable headers. Listed boards SHALL retain canonical order and show accessible counts for Decisions, FYIs, Actions and Todos, including zero values. Display filtering SHALL NOT change board authorization.

The main pane SHALL expose Decisions and FYIs tabs showing the selected board’s open counts, never aggregate tab counts. Open cards SHALL be ordered by item ID and resolved items omitted on initial load. An empty selected board SHALL show `Nothing open for <name>` in both tabs except for the transient confirmation after Submit. Both tabs SHALL stay available with zero counts. An allowed board requested by URL or launch ticket SHALL be selected even when empty. Without an explicit selection, the page SHALL select the first board with non-deferred open items, falling back to the first board with deferred items. With no such board the page SHALL show a whole-page empty state. Initial tab SHALL be Decisions unless only FYIs are open; a valid focus SHALL select the item’s tab and scroll/highlight it. Subsequent coordinator changes SHALL preserve the user-selected tab and all drafts/queued actions.

A structured decision SHALL render its subject as question, body as situation, selectable option cards with label, summary, Upside and Downside rows, Recommended pill/reason, dashed Something else card and optional note. A plain decision SHALL show subject, body and required note. The Decisions tab SHALL offer a take-recommendations button selecting only recommended undecided decisions on the selected board. FYIs SHALL render subject/body with the same safe text/link renderer, comment field and exclusive Comment, Dismiss, or Comment and dismiss pending action. A non-whitespace general comment SHALL queue Comment when no FYI action is selected. Clearing the note SHALL unqueue an implicit Comment when no annotations remain. Comment actions SHALL require a non-whitespace note or a saved annotation. One persistent Review queued control and two submission controls, Submit and Submit & close, SHALL cover all queued actions across boards and tabs. Submission SHALL require at least one queued action and valid required notes for every queued card, including hidden tabs and unselected boards.

Review queued SHALL be explicit, contain only actually queued responses grouped by board owner, and use left-aligned content, one status line per item and small left-aligned action buttons. The footer SHALL omit cumulative confirmed counts, use correct singular board/coordinator labels, and disable submission when nothing is queued.

Saved annotations SHALL additionally queue feedback and satisfy comment content as defined by Queued annotation feedback; typing in an unsaved annotation composer alone does not queue feedback, and answer-note rules still apply. FYI Dismiss with saved annotations SHALL be visibly Comment and dismiss. Annotation-only decision comments SHALL use the same global review/submit controls.

#### Scenario: Membership mirrors the rail

- **WHEN** Hera shows visible coordinators, a hidden coordinator, an archived coordinator and plain workers
- **THEN** the page lists eligible coordinators in rail order subject to the open item filter and excludes hidden/archived coordinators and worker roles

#### Scenario: Nested sub-coordinator

- **WHEN** a visible coordinator owns a sub-coordinator plus plain workers
- **THEN** the sub-coordinator is indented beneath its canonical parent and workers are absent

#### Scenario: Selected board becomes empty

- **WHEN** the selected board loses its last unresolved item
- **THEN** it stays selected and listed with four muted zeros until the user navigates away

#### Scenario: Refresh changes rail membership

- **WHEN** a refresh reveals a board's first unresolved item or the resolution of its last one
- **THEN** the board appears or disappears in canonical order, subject to the selected-board and ancestor-header rules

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

#### Scenario: FYI note queues a comment

- **WHEN** Aaron enters a non-whitespace general comment on an FYI with no selected action
- **THEN** the page queues Comment, includes it in Review queued and Copy responses, and leaves the FYI open after submission. Clearing the note unqueues the implicit comment when there are no annotations.

## ADDED Requirements

### Requirement: Aligned Decide rail counts

Each selectable coordinator or task board row SHALL end with one compact rounded group containing its Decisions, FYIs, Actions and Todos counts in that order. Hairline dividers SHALL separate the segments. Nonzero counts SHALL retain their category colors and zeros SHALL be dim and neutral. The rail and drawer SHALL show a faint D F A T legend above the roster, aligned to its count columns. Each count SHALL have a tooltip identifying its category. A queued response or needs-attention dot SHALL occupy a fixed slot immediately before the group. The slot SHALL retain its space while the dot is hidden.

The desktop rail SHALL fit common long board names at 1440px, with ellipsis for names that exceed the available space. The selected board SHALL remain readable at 1280px with annotations open.

#### Scenario: Compare coordinator and task counts

- **WHEN** a coordinator and a task have different counts and only one has a queued response
- **THEN** each category lines up with its legend and equivalent segment on the other row, zero slots are dim, and the dot's visibility does not move the groups

#### Scenario: Read a long board name

- **WHEN** a desktop viewport is 1440px wide
- **THEN** a name such as `customer-login-analytics` fits before the count group
