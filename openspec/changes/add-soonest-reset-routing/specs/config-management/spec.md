## ADDED Requirements

### Requirement: Backend routing strategy is configurable

Argus SHALL accept `ordered`, `headroom` and `soonest_reset` as values of `[backend_routing].strategy` in `config.toml`. Local TUI Backend Tiers Settings SHALL show the effective strategy and allow selecting those values when TOML does not specify the key. An explicit TOML key SHALL override the stored Settings strategy independently of which source supplies the tier list. Settings SHALL persist valid selections for later routing and reject invalid selections. With no strategy from either source, Argus SHALL use `ordered`. An unrecognized TOML value SHALL be logged once per value and resolve as `ordered`. Strategy changes SHALL apply to the next automatic routing decision without a restart.

#### Scenario: Existing setups keep their behavior

- **WHEN** the strategy is omitted from both sources or explicitly set to `ordered` or `headroom`
- **THEN** Argus uses the corresponding existing strategy behavior

#### Scenario: Settings opt in without editing the tier list

- **WHEN** TOML defines tiers but omits the strategy and the user selects Soonest weekly reset in local Settings
- **THEN** the next new automatic routing choice uses `soonest_reset` against those tiers

#### Scenario: TOML overrides a prior Settings selection

- **WHEN** Settings has stored `soonest_reset` and TOML specifies `headroom`
- **THEN** the next choice uses headroom and local Settings shows the strategy as managed by TOML
