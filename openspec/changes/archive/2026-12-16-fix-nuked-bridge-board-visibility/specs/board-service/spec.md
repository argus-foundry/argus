## MODIFIED Requirements

### Requirement: Board identity mapping

Each Argus coordinator role that owns a board SHALL map to exactly one Takk board keyed by its role ID. Team and sub-coordinator boards SHALL use `argus:role:<role_id>`, and standalone task boards SHALL use `argus:task:<role_id>`. Argus SHALL keep that board's title, parent board, order and visibility in step with the Hera rail's canonical board navigation. An explicit sub-team link whose bridge role or parent orchestrator has been nuked SHALL be treated as absent by both the rail and board navigation, so the sub-team's board is visible as a top-level board exactly when the rail shows it as a top-level team. A link whose bridge role is archived but not nuked SHALL keep denying the branch. Promoting a task board SHALL update the same board and preserve its item IDs.

#### Scenario: Nested sub-coordinator

- **WHEN** a visible coordinator has a visible sub-coordinator with board items
- **THEN** the sub-coordinator's Takk board names the coordinator's board as its parent, in rail order

#### Scenario: Task board promotion

- **WHEN** Argus promotes a standalone task board to a team
- **THEN** its Takk board external key changes to the team prefix and the board and item IDs remain stable

#### Scenario: Sub-team whose bridge worker was nuked

- **WHEN** a sub-team is linked under a worker and that worker is nuked while the sub-team stays live
- **THEN** the rail shows the sub-team as a top-level team, its Takk board is visible with no parent board, and a decision link for its coordinator opens Decide

#### Scenario: Sub-team whose bridge worker was only archived

- **WHEN** a sub-team's bridge worker is archived but not nuked
- **THEN** board navigation still omits the sub-team's branch and its Takk board stays hidden

## ADDED Requirements

### Requirement: TUI browser launch names a hidden board

When the TUI asks the daemon for a decision link and the daemon refuses because the coordinator's board is not visible on the rail, the TUI SHALL report that the team's board is hidden from the rail. It SHALL NOT tell the user to check the API settings for that refusal.

#### Scenario: Board not visible

- **WHEN** Aaron presses `o` on a coordinator whose board the daemon refuses as not visible
- **THEN** the status bar says the team's board is hidden from the rail
