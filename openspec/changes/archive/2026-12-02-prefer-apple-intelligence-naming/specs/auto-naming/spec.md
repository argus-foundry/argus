## ADDED Requirements

### Requirement: Prefer the installed Apple Intelligence naming utility

For opted-in automatic naming, Argus SHALL try the adjacent Apple Intelligence helper first on macOS when installed. Argus SHALL pass only bounded task description text and naming instructions, use a fresh on-device session without tools, and validate the result with its existing slug validator. The local attempt SHALL be asynchronous to creation, have one short deadline within the existing overall budget, and not retry.

#### Scenario: The local model produces a valid name

- **WHEN** Apple Intelligence returns a valid slug and the initial name is still current
- **THEN** Argus renames the display name via the existing atomic rename and event flow without invoking the backend utility
- **AND** this also works for tasks whose backend does not have a naming adapter

#### Scenario: The helper or model cannot produce a name

- **WHEN** the helper is missing, unsupported, unavailable, times out, or returns invalid output
- **THEN** Argus tries the existing task-backend utility where supported or keeps the original slug
- **AND** the local attempt SHALL NOT prevent normal task creation

#### Scenario: A user-provided name wins

- **WHEN** an explicit name is supplied at creation or a manual rename changes the initial slug while the local request runs
- **THEN** the Apple Intelligence path SHALL NOT overwrite that name
