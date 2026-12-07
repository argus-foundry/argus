## REMOVED Requirements

### Requirement: Hera orchestration tab

**Reason**: Replaced by the Projects tab requirements below.

**Migration**: None; the tab and its `g` hotkey remain.

## ADDED Requirements

### Requirement: Projects tab coordinator tree

The PWA SHALL provide the "Projects" tab (second tab, `g` hotkey) rendering `GET /api/hera` as a tree of coordinators arranged like the TUI rail: a Pinned section (pinned orchestrators, then pinned agents with their lineage), the Active, Backlog, Blocked and Done groups of top-level coordinators with exactly one group open at a time, a Freelance section, and a collapsed Archive section. Agents SHALL appear only under an expanded coordinator; nested sub-coordinators SHALL nest under their bridging row; hidden agents SHALL sit in a per-coordinator Archive fold. A collapsed coordinator SHALL still show the chain down to each agent waiting on the user. The tab SHALL offer a name filter that keeps ancestors, a jump-to-next-waiting control, and the existing orchestrator and role actions. All names rendered into the DOM MUST be HTML-escaped.

#### Scenario: Only coordinators at rest
- **WHEN** nothing is waiting on the user and no coordinator is expanded
- **THEN** only coordinator rows are listed under the open group

#### Scenario: Collapsed coordinator reveals a blocked agent
- **WHEN** an agent inside a collapsed coordinator is waiting on the user
- **THEN** that agent's row is shown beneath the coordinator and its other agents are not

#### Scenario: Opening a group closes the others
- **WHEN** the user opens the Backlog group
- **THEN** the Active group's rows are hidden

#### Scenario: Empty roster
- **WHEN** the roster has no orchestrators and no freelance roles
- **THEN** an empty state pointing at "+ Project" is shown

### Requirement: Projects tab glyphs and colours match the TUI

Row glyphs SHALL follow the TUI's status precedence (needs input, working, accepted, ready to close, failed, done, idle, live, not running), and their colours SHALL be the TUI theme's values, defined once as CSS custom properties: needs-input orange (never red), working spinner orange, idle moon blue, done green, failed red, selected row pink, archived and detached rows dim, "PR" tag blue, board envelope red, orange or blue by urgency.

#### Scenario: Needs input is orange
- **WHEN** a role is waiting on the user
- **THEN** its `?` glyph uses the needs-input orange token

### Requirement: Projects tab narrow layout

On narrow screens, tapping a coordinator or sub-coordinator row SHALL request that role's board decision link and navigate to the returned same-origin Decide page; the disclosure control SHALL expand its agents, "Join" SHALL open its session, and tapping an agent or freelance row SHALL open that session. Open group, expanded rows, scroll position and the return to this tab SHALL be restored after coming back, using browser storage that fails safely.

#### Scenario: Open a board
- **WHEN** the user taps a coordinator row on a phone
- **THEN** the browser navigates to Decide with that coordinator's board selected

#### Scenario: Board unavailable
- **WHEN** the link request fails
- **THEN** a message is shown and the tab stays in place

#### Scenario: Return restores the tree
- **WHEN** the user returns to the app after opening a board
- **THEN** the Projects tab is shown with the same open group, folds and scroll position

### Requirement: Projects tab wide layout

On wide screens (at least 660 by 500 CSS pixels) the tab SHALL show the tree as a left rail of about 28% width and the selected coordinator's board on the right under a header with its name and "Join session". The board SHALL be framed only when the Decide response headers permit same-origin framing; otherwise the pane SHALL show an "Open board" link-out. A joined session SHALL cover only the right pane until the user taps "‹ Board".

#### Scenario: Framing allowed
- **WHEN** `/decide` permits same-origin framing
- **THEN** the pane shows the coordinator's board in a frame, and joining a session and returning does not reload it

#### Scenario: Framing refused
- **WHEN** `/decide` responds with `frame-ancestors 'none'`
- **THEN** the pane shows the "Open board" control and no frame

#### Scenario: Session over the board
- **WHEN** the user taps "Join session"
- **THEN** the terminal covers the board pane, the rail stays usable, and "‹ Board" returns to the board

### Requirement: Start a project from the web

The Projects tab SHALL offer "+ Project", a form with Repository, goal and optional name, and under Advanced: agent backend (Claude-capable only), account, model and base branch. Submitting SHALL call `POST /api/hera/orchestrators`, then show and join the new coordinator. A failure SHALL be shown in the form without losing its contents.

#### Scenario: Create and join
- **WHEN** the user submits a repository and a goal
- **THEN** the new coordinator appears selected and its session opens

#### Scenario: Goal required
- **WHEN** the goal is empty
- **THEN** the form says so and nothing is posted
