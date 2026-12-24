## ADDED Requirements

### Requirement: Rollback after a board schema upgrade

The deploy rollback SHALL restore the backed-up board store when the live store's schema version is newer than the backup's, keeping the upgraded store aside, and the backup SHALL copy the board database consistently.

#### Scenario: Keep-database rollback after an upgrade
- **WHEN** rollback keeps today's database and the board store was upgraded since the backup
- **THEN** the backed-up board store is restored and the upgraded one is renamed, not deleted
- **AND** ids already issued by the upgraded store are not issued again, so later responses still reach the agent

#### Scenario: A restore step fails
- **WHEN** rollback cannot assemble or verify the backed-up board store
- **THEN** the live store is left in place, the daemon is not started, and rollback reports failure

#### Scenario: No schema change
- **WHEN** the board store's schema version matches the backup's
- **THEN** rollback leaves the board store in place
