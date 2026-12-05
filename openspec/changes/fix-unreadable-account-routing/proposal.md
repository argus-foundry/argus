## Why

On 2026-12-04 the `personal` Claude account's saved sign-in broke at 07:12:47, when Claude Code itself rewrote the credential during an Argus usage probe. From then on:

- every usage probe of that account timed out after 45 seconds, because the `/usage` screen showed no plan bars, only an "Estimated cost" session block;
- every real session on it stopped at "Not logged in · run /login" / "Login expired · Please run /login".

Argus never learned any of this. A probe timeout counts as "unknown", and the headroom strategy ranks "unknown" above every account it knows is over its threshold. So once the last-known reading aged out, routing sent every hourly task to the broken account (`known=false usage=0`), even though the default account was healthy at a known 54%. An account Argus cannot read must not beat one it can, and an account its sessions prove is unusable must not be picked at all.

## What Changes

- The Claude usage probe recognizes two outcomes it currently waits out until the 45-second timeout:
  - the signed-out state: Claude Code's sign-in prompt, or a Usage tab rendered without plan usage windows;
  - a screen it cannot classify.

  A signed-out result is reported at once. A timeout logs the rendered screen it got stuck on (bounded and stripped), so the next new screen diagnoses itself.
- Argus keeps a per-account health state next to the usage cache: `ok`, `signed_out` (with when it was first seen), or `unreadable` (consecutive probe failures with no successful reading). A successful reading, from the probe or from a live session's bridge measurement, returns the account to `ok`.
- Running Claude sessions teach Argus too. When a live session on an account shows Claude Code's signed-out notice, that account is marked `signed_out` immediately, without waiting for the next probe. A live session hitting its usage limit is already reported as 100% through bridge rate-limit measurements; this change keeps that path and adds tests for it.
- Headroom routing ranking becomes:
  1. known with room;
  2. no reading, but healthy;
  3. known over threshold (least-used);
  4. `unreadable`.

  A `signed_out` account is never chosen. If every tier is excluded, resolution returns empty and the existing default-backend fallback applies. Last-known recall is not used for a `signed_out` account. The `ordered` strategy skips `signed_out` tiers and treats `unreadable` like unknown.
- Argus checks which Claude login each account is actually signed in to, using the non-secret account and organization IDs in its `.claude.json`. When two Argus accounts are the same login (as on 2026-12-04 at 20:28, when `personal` was re-logged into the work account), the later one gets health `duplicate`. It is no longer probed, so the other login's usage is never filed under its name, and it is treated like `signed_out` until the identities differ again.
- The resident's automatic account choice treats a `signed_out` or `duplicate` account as unusable, the same as a depleted one.
- Settings shows each Claude account's health: "signed out, run /login", or "usage unreadable since <time>". This appears in both TUI Usage Limits and web Settings, through the existing `GET /api/usage` snapshot, which gains a `health` field.
- The daemon logs every health transition once, at WARN level, and logs nothing when the health is unchanged.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `usage-budget-routing`:
  - the probe distinguishes signed-out and unclassifiable screens;
  - probe failures update a per-account health state instead of being fully silent;
  - live sessions can mark an account signed out.
- `backend-tier-routing`:
  - headroom ranking places `unreadable` below over-threshold accounts and excludes `signed_out` accounts;
  - `ordered` skips `signed_out` tiers;
  - last-known recall is ignored for a signed-out account.
- `resident-agent`: automatic account choice treats a signed-out account as unusable.
- `settings-view`: the TUI and web usage readouts show account health.
- `account-move`: an `auto` move of a Claude task skips signed-out and duplicate-login accounts.

## Impact

- **Code:**
  - `internal/usagebudget`: probe classification, health state, screen dump on timeout.
  - `internal/backendtier/choice.go`: ranking.
  - `internal/agent/accountusage.go`: usable-account helper for the resident.
  - the daemon session watcher: signed-out detection on live Claude sessions.
  - `internal/providerusage` and `internal/model`: the `health` field.
  - `internal/tui` Settings Usage Limits.
  - web Settings in `internal/api/static`, with a `SW_VERSION` bump.
- **API:** additive `health` and `health_since` fields on each Claude account in `GET /api/usage`.
- **macOS:** it reads usage through `/api/accounts`, not `/api/usage`, and has no usage-routing settings. Showing health there is a named follow-up (`macos-account-health`), consistent with the standing macOS gap list.
- **No config change.** The health state is in-memory and rebuilt from probes after a daemon restart, like the usage cache.
- **Out of scope (follow-ups):**
  - moving an already-running task off a signed-out account automatically;
  - repairing the credential, which only the user can do with `/login`.
