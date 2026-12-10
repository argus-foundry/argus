# Source Installation

## Purpose

Install Argus and its optional Apple Intelligence helper from a source checkout without making Swift a requirement for a Go-only installation.

## Requirements

### Requirement: Complete source installation

The source checkout SHALL provide a `make install` target that installs the Argus Go binaries to the normal Go install destination and attempts the optional Apple naming helper on Apple silicon with a supported macOS and SDK. Bare `make` SHALL remain build-only. The Go-only install SHALL remain available without Make or Swift.

#### Scenario: Eligible Mac installs from source

- **WHEN** a source install succeeds on an eligible Mac
- **THEN** the helper is installed next to the Argus binary in the same Go install directory

#### Scenario: Platform or SDK is unsupported

- **WHEN** the platform or SDK cannot build the helper
- **THEN** the Go install remains usable and Swift is not required

#### Scenario: Optional helper installation fails

- **WHEN** the Go install succeeds but the eligible helper installation fails
- **THEN** the target reports a warning, retains any previously installed helper, and exits successfully

#### Scenario: Go installation fails

- **WHEN** the Go installation fails
- **THEN** the target exits unsuccessfully and does not attempt the helper installation
