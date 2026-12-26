## ADDED Requirements

### Requirement: Launch surfaces report quota-blocked tier selection

When `soonest_reset` finds no allowed automatic route because of quota, the authenticated launch preview SHALL return a no-route projection with a safe user-facing quota reason. A creation request blocked by the same policy SHALL return HTTP 422 with a user-facing quota reason and no created task. TUI, web and macOS task creation SHALL surface the reason through their launch preview and submission feedback. Launch SHALL reevaluate its own snapshot and reservations because conditions can change between preview and submit.

#### Scenario: Launch becomes blocked after preview

- **WHEN** preview finds an eligible tier but all routes become quota-blocked before submit
- **THEN** the REST launch returns 422 and the client shows the quota reason without claiming the task started
