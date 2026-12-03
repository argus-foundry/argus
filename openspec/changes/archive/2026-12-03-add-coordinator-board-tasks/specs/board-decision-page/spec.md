## ADDED Requirements

### Requirement: Read-only Tasks in Decide

Decide SHALL honor an explicit Task launch focus with the owning coordinator, Tasks tab and item selected. A launch targeting a finished Task SHALL accept the same role-scoped focus URL and enable Show finished to reveal the item. Normal attention launches SHALL keep their human-facing focus policy. Tasks cards SHALL expose the canonical task state, blocker details and linked evidence, including unavailable status, on desktop and phone. Task inspection and tab switching SHALL preserve pending drafts and queued responses for other items. The page SHALL exclude Tasks from the human response queue, completion controls, annotations and defer controls. The Tasks tab SHALL offer a focusable Show finished toggle with an accessible pressed state and use its opt-in scoped Decide item read to retrieve finished Tasks.

#### Scenario: Open a Task from the TUI with a draft present

- **WHEN** Aaron follows a Task-focused board launch and the same coordinator has an open decision and an existing Decide draft
- **THEN** the page selects the Task on its owner's board, shows its state and blocker or link details as applicable, and preserves the draft
- **AND** the Task offers no response action and contributes nothing to the queue

#### Scenario: Finished history on a phone

- **WHEN** Aaron enables Show finished on a phone with a queued response for another tab
- **THEN** Done and Dropped rows appear with readable outcomes and expandable notes
- **AND** disabling Show finished hides them and leaves the queued response intact

#### Scenario: Open a finished Task from the TUI

- **WHEN** Aaron follows a role-scoped link targeting a finished Task
- **THEN** Decide enables Show finished on the owning coordinator's Tasks tab, expands the requested row and focuses its summary

## MODIFIED Requirements

### Requirement: Action and board todo parity in Decide

The SPA board, shared Decide rail and standalone /decide page SHALL expose Decisions, FYIs, Actions, Todos and Tasks in that order, with per-kind counts and all-kind launch focus. Pending items and board todos SHALL remain accessible without contributing to human-attention badges. The common priority order SHALL apply within each human-facing filtered view. Tasks SHALL use the coordinator-board task order and expose task evidence and blocker details in a read-only view. New cards SHALL show trigger/readiness, action blocking state and an exact copy control for command/step text. Action controls SHALL offer Done. Unstarted board todo controls SHALL offer Done, Dropped and Start it, with optional notes on these work actions. The page SHALL NOT execute stored steps. Existing tab shortcuts SHALL retain their cycling behavior. Every tab SHALL be accessible by visible controls, normal keyboard focus and adjacent-tab phone swipes.

#### Scenario: Open action from the TUI

- **WHEN** Aaron opens the selected action in the browser
- **THEN** its coordinator and Actions tab are selected with the exact step, Copy and Done visible

#### Scenario: Phone future work

- **WHEN** Aaron selects Todos at phone width to review his later follow-ups
- **THEN** deferred triggers, Done/Dropped and optional note remain reachable without horizontal overflow or keyboard shortcuts

### Requirement: Aligned Decide rail counts

Each selectable coordinator or task board row SHALL end with one compact rounded group containing its Decisions, FYIs, Actions, Todos and Tasks counts in that order. Hairline dividers SHALL separate the segments. Nonzero counts SHALL retain their category colors and zeros SHALL be dim and neutral. The rail and drawer SHALL show a faint D F A T Tk legend above the roster, aligned to its count columns. Each count SHALL have a tooltip identifying its category. A queued response or needs-attention dot SHALL occupy a fixed slot immediately before the group. The slot SHALL retain its space while the dot is hidden.

The desktop rail SHALL fit common long board names at 1440px, with ellipsis for names that exceed the available space. The selected board SHALL remain readable at 1280px with annotations open.

#### Scenario: Compare coordinator and task counts

- **WHEN** a coordinator and a task have different counts and only one has a queued response
- **THEN** each category lines up with its legend and equivalent segment on the other row, zero slots are dim, and the dot's visibility does not move the groups

#### Scenario: Read a long board name

- **WHEN** a desktop viewport is 1440px wide
- **THEN** a name such as `customer-login-analytics` fits before the count group
