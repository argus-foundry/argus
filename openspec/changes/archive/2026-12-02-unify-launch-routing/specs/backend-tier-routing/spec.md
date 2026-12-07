## ADDED Requirements

### Requirement: Quota-aware model defaults inside a backend

An opt-in launch policy SHALL select concrete targets consisting of a backend, exact provider/model where applicable, and a credential binding. Quota gates SHALL use the bound quota identity and the requested windows independently. Policies SHALL distinguish missing, stale and expired observations from measured zero. Explicit backend/model/account constraints and coordinator capability gates SHALL not be bypassed; valid diligence model selections SHALL take precedence over usage-aware model defaults.

#### Scenario: Both Claude windows have headroom

- **WHEN** a fresh unpinned Pi session matches an ordered policy preferring Sonnet and both bound Claude windows are known and strictly below 80%
- **THEN** Argus SHALL launch Pi with the configured Anthropic Sonnet target

#### Scenario: A Claude window is capped or unverified

- **WHEN** either required window is at or above 80%, stale, expired, missing or not attributable to the credential binding
- **THEN** Argus SHALL skip Sonnet and use the first eligible configured fallback
- **AND** if no fallback is eligible, Argus SHALL report no eligible route instead of silently selecting another credential or Pi's default

### Requirement: Preview and launch decision provenance

A preview SHALL evaluate a cached snapshot without refreshing usage, reserving capacity or starting a session. On launch, Argus SHALL persist the intended target and a safe reason while preserving the user's original model intent separately. A same-session resume SHALL NOT reevaluate quota or override a later in-session model choice. Observed model and configured route SHALL be labeled separately.

#### Scenario: Quota changes after preview

- **WHEN** a preview differs from the launch decision due to a newer snapshot or concurrent reservation
- **THEN** Argus SHALL present the applied launch decision as authoritative and preserve its reason

### Requirement: Compatibility cutover for existing backend tiers
Existing ordered/headroom tiers SHALL retain their configured data and semantics by default. The optional `launch_routing.legacy_mode = "shadow"` SHALL compare legacy and shared rankers using the same scored candidates with no additional probes or reservations. The explicit `"unified"` setting SHALL select the shared ranker when it agrees, and preserve the old result and log a divergence when it does not. Existing capability/account filters SHALL remain in force.

#### Scenario: A legacy policy is unchanged
- **WHEN** no migration setting is present, or `legacy_mode = "legacy"`
- **THEN** Argus SHALL continue using the legacy ranker and existing tier configuration
