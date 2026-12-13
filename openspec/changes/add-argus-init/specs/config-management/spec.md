## ADDED Requirements

### Requirement: Per-project model override

A project SHALL accept an optional model override (`[projects.<name>] model`). A task created in that project without an explicit model SHALL use the project's model override when the task resolves to the project's own backend override. An explicit model on the task SHALL win.

#### Scenario: Project model applied

- **WHEN** project `api` has backend `claude` and model `sonnet` and a task is created there without a model
- **THEN** the task runs on Claude with model `sonnet`

#### Scenario: Explicit model wins

- **WHEN** a task is created in project `api` with model `opus`
- **THEN** the task runs with model `opus`

### Requirement: Routing strategy is settable outside config.toml

The backend routing strategy (`ordered` or `headroom`) SHALL be storable as a DB config key, so the setup wizard and Settings can write it. A strategy set in config.toml SHALL win over the stored value.

#### Scenario: Wizard writes the strategy

- **WHEN** the setup wizard chooses Automatic and config.toml sets no strategy
- **THEN** the effective routing strategy is `headroom`
