## Why

OpenAI shipped GPT-6.2 (`gpt-6.2-sol`, the everyday coding model, and `gpt-6.2-astra`, the most capable one). The local Codex CLI already offers both, but Argus validates Codex models against a hardcoded list that stops at `gpt-6.1-sol`. Right now any diligence profile that names a 6.2 model fails `argus validate`, and Codex rollout cost accrual can't price 6.2 calls.

## What Changes

- Add `gpt-6.2-sol` and `gpt-6.2-astra` to the Codex backend's curated `KnownModels` list. Existing ids stay, so pinned tasks and profiles keep working.
- Move the seed diligence profiles to the 6.2 lineup, keeping the heavy/light tiers: `gpt-6-astra` becomes `gpt-6.2-astra` and `gpt-6-sol` becomes `gpt-6.2-sol`. `gpt-6-luna` stays, because there is no 6.2 Luna.
- Add rate-table entries for `gpt-6.2-sol` and `gpt-6.2-astra` to the embedded `rates.toml`, so 6.2 Codex calls produce a cost figure.
- Bump the supervisor spawn surface, since `backends.go` is spawn-observable.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cost-estimation`: the embedded default rate table must also seed `gpt-6.2-sol` and `gpt-6.2-astra`.
- `diligence-profiles`: accept both GPT-6.2 ids and move the embedded seed profiles' Sol/Astra choices to GPT-6.2 while retaining older selectable ids and Luna choices.

## Impact

- **Code:** `internal/agent/backends.go`, `internal/profiles/seeds/*.toml`, `internal/pricing/rates.toml`, `internal/daemon/surface.go`, and the tests that mirror `KnownModels`.
- **Docs:** README model list, knowledge gotchas, and the `update-agent-models` skill text.
- **Existing installs:** an already-installed `~/.argus/rates.toml` is never overwritten, so the 6.2 blocks have to be added there by hand.
- **Frontend parity:** the TUI reads the curated backend list directly; REST exposes the same list through backend configuration for web and macOS clients. Costs remain daemon-computed for all three surfaces, with no wire-contract or client-specific behavior change.
