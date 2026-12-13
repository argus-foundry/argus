## REMOVED Requirements

### Requirement: Build via go install

**Reason**: A Go-only rebuild omits the optional Swift helper.
**Migration**: Use the shared source installer.

## ADDED Requirements

### Requirement: Build via the source installer

An update run SHALL run `make install` in the configured source directory after the existing source-sync step. It SHALL return accumulated stdout and stderr on either outcome.

#### Scenario: Optional helper fails during update

- **WHEN** the install target succeeds and reports an optional helper warning
- **THEN** the warning appears in the returned output and the update follows the existing success and respawn flow

#### Scenario: Install target fails

- **WHEN** the install target fails
- **THEN** the update reports failure with its output and does not trigger a daemon restart
