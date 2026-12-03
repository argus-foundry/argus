## ADDED Requirements

### Requirement: Reuse the native Decide tab

Native Decide launchers SHALL use a shared opener. On macOS it SHALL attempt to activate an existing tab in the default browser whose origin and `/decide` path match the launch URL, regardless of the current board or query. It SHALL raise the matched window, select the tab, and hand off the requested board and item without replacing an active Decide document. The existing opener SHALL run on other platforms and whenever reuse is unavailable, denied, or exceeds approximately 1.5 seconds. Automation denial SHALL be logged at most once per process without credentials.

#### Scenario: Relaunch an open board

- **WHEN** a supported default browser has the Decide page open and the user launches the same board from Argus
- **THEN** the existing tab comes to the front, the page applies the new launch session and the existing item-focus rules, and typed notes remain in the page

#### Scenario: Switch boards from Argus

- **WHEN** a supported default browser has Decide open on another board for the same Argus instance
- **THEN** the same document selects the requested board and keeps its drafts across boards

#### Scenario: Reuse unavailable

- **WHEN** the platform or browser lacks reuse support, a matching tab is absent, or automation fails or times out
- **THEN** the standard opener receives the original launch URL
