## ADDED Requirements

### Requirement: Local paths are actionable in the coordinator board

The web workspace coordinator board SHALL apply the same local path detection, encoded file URLs and copy actions as Decide to rendered item bodies, option details and saved notes.

#### Scenario: Copy a board path in the workspace

- **WHEN** an operator expands a coordinator board item that cites a local path
- **THEN** the path offers the corresponding browser and clipboard actions without changing board state
