## MODIFIED Requirements

### Requirement: Local paths are actionable in Decide

The Decide page SHALL identify absolute and home-relative local paths in rendered decision, FYI and action bodies, option summary and tradeoffs, and rendered notes. It SHALL preserve ordinary text and current link, code and annotation behavior. Each recognized path SHALL offer Copy path. When embedded in Argus, activating a recognized path SHALL use the configured local-files API and open the shared file viewer.

#### Scenario: Copy an absolute screenshot location

- **WHEN** a card contains an absolute path
- **THEN** Decide offers a Copy path action for the original path

#### Scenario: Open from an HTTP page

- **WHEN** an operator activates an allowed absolute screenshot path on an HTTP(S) Decide page embedded in Argus
- **THEN** the modal shows the screenshot

#### Scenario: Home is unavailable

- **WHEN** a note cites a home-relative path and the page has no configured file viewer
- **THEN** the operator can copy the written path

#### Scenario: Clipboard is blocked

- **WHEN** the browser refuses an automatic copy
- **THEN** Decide presents selectable text for manual copy

#### Scenario: Open a home-relative path

- **WHEN** a rendered note cites a shareable path beginning with `~/`
- **THEN** the Argus daemon resolves the home directory and the modal opens that file

#### Scenario: Report an unavailable file

- **WHEN** the daemon denies a requested file or the file is absent
- **THEN** the modal explains the response and preserves the Copy path action
