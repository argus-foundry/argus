## ADDED Requirements

### Requirement: PTY owner quota handoff
The daemon SHALL publish bounded, identity-scoped quota snapshots for an opted-in launch policy. Each window SHALL retain its percent, measurement time and reset or freshness deadline. The actual PTY owner SHALL recheck stock Pi OAuth and the exact model before a routed fresh launch, and SHALL NOT fall back to API-key billing. Explicit default-account attestation SHALL be required; named accounts are not supported in this rollout. Native launches and routed Pi launches on the same identity SHALL share the launch owner's optional burst guard, separate from measured usage.

#### Scenario: A launch reply is lost
- **WHEN** a client cannot determine whether the owner started its session
- **THEN** the reservation SHALL remain with the actual owner until completion, later qualifying usage evidence, or its bounded hold; the caller SHALL NOT undo it merely because it timed out
