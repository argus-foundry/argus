## ADDED Requirements

### Requirement: Side-by-side viewport segments split navigation and content

The web SPA and installed PWA SHALL use two browser-reported side-by-side viewport segments for Tasks and Projects. Navigation and its controls SHALL fit the left segment, and the active content pane SHALL fit the right segment. Pane edges SHALL follow the reported segment bounds, and the hinge gap SHALL remain clear of pane content. The Tasks rail SHALL remain independently scrollable with task detail open. Projects SHALL offer in-pane board navigation in this posture, including below the ordinary wide-layout breakpoint. Posture-only changes SHALL preserve active content and terminal attachment while the terminal refits to its visible pane. The existing responsive layout and navigation SHALL apply whenever two side-by-side segments are unavailable.

#### Scenario: Open task detail across a hinge

- **WHEN** the user opens a task in a viewport with two side-by-side segments of unequal widths and a hinge gap
- **THEN** the task rail remains visible and independently scrollable in the left segment and task detail fills the right segment without overlapping the hinge

#### Scenario: Use Projects across a hinge

- **WHEN** the user selects a coordinator and opens a session in Projects while the browser reports two side-by-side segments
- **THEN** the Projects rail stays usable in the left segment, and the board and then the session use the right segment

#### Scenario: Change posture with a task open

- **WHEN** side-by-side segments appear or disappear while the user views an active terminal
- **THEN** the open task stays selected, the terminal refits to the applicable layout, and the active attachment is retained

#### Scenario: Use a continuous or vertically segmented viewport

- **WHEN** the browser exposes a single viewport, exposes only stacked segments or lacks the Viewport Segments API
- **THEN** Tasks and Projects use their existing responsive layouts and navigation
