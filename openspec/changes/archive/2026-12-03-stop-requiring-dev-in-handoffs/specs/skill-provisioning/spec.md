## ADDED Requirements

### Requirement: Argus handoff transfers context without prescribing skills

The builtin `argus-handoff` skill SHALL NOT select or require a skill for the receiving agent. It SHALL omit "Invoke First" from the generated handoff and present the transferred context as reference data in both KB and direct modes. It MAY preserve user-supplied workflow context as reference, without making it a prerequisite imposed by Argus. This does not override independent user or project instructions.

#### Scenario: Remaining work maps to a skill

- **WHEN** remaining work maps to a broad skill such as `/dev` or a task-specific skill
- **THEN** the handoff contains neither an "Invoke First" section nor a skill requirement from Argus

#### Scenario: User workflow context is relevant

- **WHEN** the user provided workflow context needed to understand the work
- **THEN** the handoff may record it as reference without making it an Argus prerequisite

#### Scenario: Receiving prompt is workflow-neutral

- **WHEN** a handoff creates a follow-up task in KB or direct mode
- **THEN** the receiving prompt presents the handoff as reference data and tells the receiver to follow its own user and project instructions without mandating skill invocation
