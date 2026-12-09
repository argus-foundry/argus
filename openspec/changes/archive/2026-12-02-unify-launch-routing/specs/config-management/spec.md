## ADDED Requirements

### Requirement: Configurable launch policies
Argus SHALL accept TOML-only `[[launch_routing.policy]]` entries scoped to concrete Pi backend instances and ordered `[[launch_routing.policy.target]]` lists. A target SHALL name an exact supported stock Pi provider/model and the operator-attested `oauth_account = "default"`. Claude targets SHALL declare `five_hour_below` and `weekly_below`; Codex targets SHALL declare `weekly_below` only. Thresholds are strict integers 1–100. `allow_unknown_usage` defaults to false. `max_unsettled` defaults to one; zero disables the separate burst guard. Removing a policy SHALL restore static defaults on fresh starts without mutating an existing transcript or Pi's global model defaults.

#### Scenario: A conflicting backend command cannot turn policy into a silent no-op
- **WHEN** an applicable policy names a command with model/provider/other shell options or backend environment overrides
- **THEN** Argus SHALL refuse the routed launch with an actionable error
