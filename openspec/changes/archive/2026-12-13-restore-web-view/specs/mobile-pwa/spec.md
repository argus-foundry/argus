## ADDED Requirements

### Requirement: Restore the last web view

The web SPA SHALL remember the last active tab and its displayed task, selected Projects role or Projects coordinator board, when present, in device-local browser storage. On ordinary startup and when Takk Decide opens the existing same-origin Argus return URL, the SPA SHALL restore that view after authentication and data load. Explicit task and share landings SHALL retain precedence.

#### Scenario: Restore the most recently displayed tab

- **WHEN** the user reopens Argus after visiting Tasks, Projects, New or Settings
- **THEN** the web SPA opens that tab

#### Scenario: Restore a selected session or coordinator board

- **WHEN** the last view showed a task detail, a Projects worker or coordinator session, or a coordinator board on a wide screen
- **THEN** the SPA reopens the same eligible selection using the current task and roster data

#### Scenario: Selection is unavailable

- **WHEN** the saved task is closed, archived or missing, or the saved Projects selection no longer has a live eligible target
- **THEN** the SPA opens the saved tab alone

#### Scenario: Closed detail stays closed

- **WHEN** the user closes the task or Projects session view before leaving the SPA
- **THEN** the next open restores the tab with the detail closed

#### Scenario: Return from Takk

- **WHEN** the user selects Back to Argus from Takk Decide opened via Argus
- **THEN** the SPA restores the Argus view previously displayed on that device

#### Scenario: Browser storage is unavailable

- **WHEN** browser storage for the last view cannot be read or written or the stored view is invalid
- **THEN** the SPA opens and remains navigable with its normal defaults
