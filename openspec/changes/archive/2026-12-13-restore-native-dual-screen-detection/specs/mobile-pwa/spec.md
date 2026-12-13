## MODIFIED Requirements

### Requirement: Side-by-side viewport segments split navigation and content

The web SPA and installed PWA SHALL span the full viewport for Tasks and Projects when the browser reports two side-by-side segments. The CSS media query SHALL activate the split independently of JavaScript posture notifications. The split SHALL also activate when valid side-by-side rectangles are exposed through the Viewport Segments API alone. Navigation and its controls SHALL fit the left segment, and the active content pane SHALL fit the right segment. Pane edges SHALL follow the reported segment bounds, and the hinge gap SHALL remain clear of pane content. The Tasks rail SHALL remain independently scrollable with task detail open. Projects SHALL offer in-pane board navigation in this posture, including below the ordinary wide-layout breakpoint. Posture-only changes SHALL preserve active content and terminal attachment while the terminal refits to its visible pane. The existing responsive layout and navigation SHALL apply whenever two side-by-side segments are unavailable.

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

#### Scenario: Use equal-width book segments reported through JavaScript

- **WHEN** a browser reports two equal-width side-by-side rectangles that meet at the fold and the CSS segment media query does not match
- **THEN** the shell spans both segments, navigation fills the left segment, and the active Tasks terminal or Projects board fills the right segment

#### Scenario: Fold without a JavaScript notification

- **WHEN** the CSS media query starts or stops matching and JavaScript receives no posture or media-query change notification
- **THEN** the active Tasks or Projects shell switches to the corresponding layout and Projects follows that layout for navigation

## ADDED Requirements

### Requirement: Opt-in viewport diagnostics

The web SPA and installed PWA SHALL provide an opt-in viewport diagnostic via `?segments-debug=1`. The diagnostic SHALL show the window dimensions, CSS media query results, JavaScript segment rectangles, computed CSS segment values, and active layout path. It SHALL update on viewport and posture changes. The opt-in SHALL persist locally and `?segments-debug=0` SHALL turn it off.

#### Scenario: Read diagnostics across a fold

- **WHEN** the user opts in and changes posture with Argus open
- **THEN** the overlay reflects the new reported geometry and active layout path without reloading the page

#### Scenario: Return without the query flag

- **WHEN** the user reloads with no flag after enabling diagnostics
- **THEN** the local opt-in still shows the overlay until the user disables it
