## MODIFIED Requirements

### Requirement: LaunchAgent plist location

On macOS, the LaunchAgent plist SHALL live at a fixed, user-scoped path derived from the user's home directory, using the canonical job label `io.github.argus-foundry.argus.daemon` as its filename.

#### Scenario: Plist path under the user LaunchAgents directory

- **WHEN** the plist path is resolved on macOS
- **THEN** it SHALL be `<home>/Library/LaunchAgents/io.github.argus-foundry.argus.daemon.plist`

## ADDED Requirements

### Requirement: Legacy launchd label migration on install

On macOS, LaunchAgent installation SHALL, before installing the current job, boot out any loaded job labeled `com.drn.argus.daemon` and delete its plist if present. No other code path SHALL modify launchd state for the legacy label.

#### Scenario: Legacy job replaced

- **WHEN** `argus daemon install` runs and `<home>/Library/LaunchAgents/com.drn.argus.daemon.plist` exists
- **THEN** the legacy job is booted out, its plist is deleted, and the job under the current label is installed and loaded

#### Scenario: No legacy job

- **WHEN** `argus daemon install` runs with no legacy plist
- **THEN** installation proceeds without any launchctl call for the legacy label
