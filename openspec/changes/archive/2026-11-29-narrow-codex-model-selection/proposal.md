## Why

Aaron decided Argus should offer only the two current Codex models, `gpt-6.2-sol` and `gpt-6.2-astra`. The curated list still carries eight older ids (`gpt-6.1-sol`, `gpt-6-sol`, `gpt-6-astra`, `gpt-6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-5.6-luna`, `gpt-5.5`), so the model picker, profile validation and spawn-time delivery all still accept them.

## What Changes

- **BREAKING:** the Codex curated `KnownModels` list becomes exactly `gpt-6.2-sol` and `gpt-6.2-astra`. Explicit task creation, schedule create/update and profile validation reject every other Codex id unless a backend's configured `models` override lists it.
- The seed `default` profile's `gpt-6-luna` archetypes (`ci_loop`, `verify`, `docs`) move to `gpt-6.2-sol`, because there is no GPT-6.2 Luna. Those archetypes cost more per token on Codex as a result.
- Bump the supervisor spawn surface, since `backends.go` is spawn-observable.
- Codex auto-naming switches from `gpt-6-luna` to `gpt-6.2-sol`.
- Refresh mirrors: tests, README, the `update-agent-models` skill, the `argus-resolve-model` builtin skill example, and the model-selection gotcha.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `diligence-profiles`: Codex selection narrows to the two GPT-6.2 ids, and seed Luna choices move to `gpt-6.2-sol`.
- `auto-naming`: Codex naming uses `gpt-6.2-sol` instead of `gpt-6-luna`.

## Impact

- **Persisted tasks** pinned to a dropped id are not bricked. Restart and resume ignore the stale pin and fall through to the profile model, then the backend default, which is existing behavior for an invalid pin.
- **Persisted schedules** pinned to a dropped id fail to launch on every fire (`ValidateExplicitModel` in `CreateAndStart`) until the schedule is edited. No compatibility shim, per the breaking-changes policy; when this shipped, none of Aaron's schedules pinned a Codex model.
- **Pricing is unchanged by this change.** `rates.toml` keeps `gpt-6.1-sol` and `gpt-6-astra`, so historical and in-flight rollouts on those models still price (see `fix-codex-rate-prices`).
- **Codex auto-naming** moves its hardcoded `gpt-6-luna` to `gpt-6.2-sol`, so naming never names a retired model. Naming calls are tiny, so the cost difference is negligible.
- **Frontend parity:** TUI, web and macOS all read the selectable list from the daemon (`KnownModels`, or `GET /api/backends`); no client code change.
