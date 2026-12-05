## ADDED Requirements

### Requirement: Board settings report a disabled board

When `[board] enabled = false`, the TUI Board settings row SHALL read "Board disabled ([board] enabled = false)" and its detail SHALL explain how to turn the board back on, and the web Settings "Board settings" button SHALL be disabled with the same reason.

#### Scenario: Disabled board in Settings

- **WHEN** the board is disabled and the user opens Settings
- **THEN** the Board category shows the disabled explanation and no board port
