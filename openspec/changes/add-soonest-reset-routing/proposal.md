## Why

Headroom routing spreads new tasks across accounts, so quota can expire unused on the account that resets first. Argus already reads account usage and reset times, so it can use that quota first while preserving a buffer for running sessions.

## What changes

- Add an opt-in `soonest_reset` strategy that prefers the earliest known weekly reset among eligible backend/account tiers.
- Use the fuller valid usage window and recent spawn reservations to enforce each tier's cutoff. Fall back to healthy tiers without readings when necessary, and report when quota leaves no automatic route.
- Reuse provider measurements for reset times. Expose strategy selection through local TUI Settings and `config.toml`.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `backend-tier-routing` governs weekly reset ranking, fallback and quota-exhaustion behavior for new launches.
- `usage-budget-routing` exposes each eligible Claude account's independently valid weekly reset to routing.
- `config-management` defines strategy values and precedence between `config.toml` and Settings.
- `rest-api` exposes the no-route outcome through the existing launch surfaces.

## Impact

The change affects tier and launch resolution, usage snapshots, local Settings, and daemon responses consumed by the TUI, web and macOS. Pi subscription and model selection within the selected backend continues to use its existing policy. Resident account ordering is a named non-goal. Web, macOS and remote TUI strategy editing are named follow-ups.
