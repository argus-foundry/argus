# usage-budget-routing Specification

## Purpose

Provides the account-wide weekly Claude usage probe and in-memory cache that `backend-tier-routing`'s tier-list resolver reads (`claude_usage` probe kind). This capability no longer performs any backend resolution of its own — that was retired by `fix-backend-routing-semantics` (see `backend-tier-routing` and `hera-coordination` for the current resolution semantics) — it owns only the probe and its cache.
## Requirements
### Requirement: Weekly usage percentage is probed and cached, never checked live

The system SHALL periodically sample Claude's five-hour session and seven-day all-models usage windows via a background probe and retain each parsed window's percentage, reset timestamp, and last-probed-at independently. Synchronous reads SHALL return the fuller still-valid window without launching a live probe. A stale window or one whose reset has passed SHALL be ignored independently; if neither window is usable, usage SHALL be unknown. Existing weekly-only output SHALL remain usable.

#### Scenario: Session pressure exceeds weekly pressure

- **WHEN** fresh session usage is 96% and weekly usage is 75%, with both resets in the future
- **THEN** the cached reading is 96%

#### Scenario: Session reset reveals the weekly window

- **WHEN** the 96% session window has reset but the 75% weekly window is still valid
- **THEN** the cached reading is 75% without requiring another probe

#### Scenario: Weekly window binds

- **WHEN** weekly usage exceeds session usage and both windows are valid
- **THEN** the cached reading is the weekly percentage

#### Scenario: Cache read never blocks a backend resolution

- **WHEN** routing reads usage
- **THEN** only cached state is read, and missing or stale state is unknown

### Requirement: The usage probe fails open on any error

The system SHALL treat any probe failure (process error, timeout, or unparseable output) as no new reading. It SHALL leave the previous cached value in place, or empty if none exists yet, rather than raising an error or blocking daemon startup. Each failure SHALL update the account's health state; see "Each Claude account carries a health state". A timeout SHALL log the probe's last rendered screen once per consecutive-failure streak. The logged screen SHALL be plain text, at most 25 non-blank lines, each line at most 160 columns. A signed-out result is not a failure (see "The probe recognizes a signed-out account").

#### Scenario: Probe subprocess fails

- **WHEN** the probe's subprocess exits non-zero or times out
- **THEN** the cached value is left unchanged, the failure is logged, the account's consecutive-failure count increases, and no error is propagated to any caller

#### Scenario: Probe output does not parse

- **WHEN** the probe's rendered output does not match the expected weekly-usage format
- **THEN** the cache is left unchanged and a parse-failure warning is logged

#### Scenario: Timeout logs the stuck screen once per streak

- **WHEN** two consecutive probes of the same account time out
- **THEN** the first logs the rendered screen it was waiting on, bounded to 25 lines of at most 160 columns, and the second logs only the timeout

### Requirement: The Claude usage probe never runs as a child session

The headless Claude `/usage` probe SHALL run with the same parent-session markers removed as an agent spawn (see `agent-execution`'s "Spawn environment strips a parent Claude Code session's runtime markers") and with `CLAUDE_CODE_FORCE_SESSION_PERSISTENCE=1`, so a daemon started from inside Claude Code never probes as a child of that session.

#### Scenario: Daemon started from inside Claude Code

- **WHEN** the daemon's environment contains `CLAUDECODE=1` and `CLAUDE_CODE_CHILD_SESSION=1` and the Claude usage probe runs
- **THEN** the probe process's environment contains neither variable and contains `CLAUDE_CODE_FORCE_SESSION_PERSISTENCE=1`

### Requirement: Fresh bridge rate limits precede hidden probes

Usage routing SHALL prefer fresh session.measure readings from live Claude bridges on the requested account. For each of five_hour and seven_day, it SHALL use the freshest measurement with a valid percentage and future reset, then return the fuller valid window. The headless probe SHALL run only when no fresh applicable reading exists. Default and named accounts SHALL remain isolated.

At startup and every 5 minutes, the headless poller SHALL probe the default account and each distinct valid Claude tier account using its CLAUDE_CONFIG_DIR, with inherited auth overrides and parent-session markers stripped as for spawning. Caches SHALL be isolated per account. Each account's fresh bridge reading SHALL skip its hidden probe; errors SHALL leave that account's previous reading unchanged and fail open under existing staleness rules.

#### Scenario: Live account reading

- **WHEN** a live bridge on the requested account has a fresh session or weekly limit
- **THEN** routing uses the fuller valid percentage without launching a hidden Claude session

#### Scenario: Different account or stale reading

- **WHEN** only another account or stale measurements exist
- **THEN** they are ignored and only the requested account's fallback is available

#### Scenario: Independent bridge window validity

- **WHEN** a bridge supplies an expired session limit and a valid weekly limit
- **THEN** the weekly limit remains usable

#### Scenario: Idle personal account is measured before routing

- **WHEN** personal is configured in a Claude tier with no live bridge
- **THEN** the startup/ticker probe measures it with its own CLAUDE_CONFIG_DIR and caches its reading independently

### Requirement: The probe recognizes a signed-out account

The Claude usage probe SHALL classify an account as signed out, without waiting for its timeout, in either of these cases:

- Claude Code shows its sign-in notice (text containing `run /login`, case-insensitive).
- The Usage tab has rendered its session cost block, but no plan usage window header (current session or current week) appears within 3 seconds after it.

A screen still marked "Refreshing…", or caught mid-frame, is not final: it SHALL neither start the 3-second wait nor decide it.

A signed-out result SHALL end the probe, leave the usage cache unchanged, and mark the account `signed_out`.

#### Scenario: Usage tab without plan windows

- **WHEN** the probe's screen shows the Usage tab with "Estimated cost" and "Total duration" and no plan window header appears for 3 seconds
- **THEN** the probe ends without waiting for its timeout and the account is marked signed out

#### Scenario: Sign-in notice

- **WHEN** the probe's screen shows "Not logged in · run /login"
- **THEN** the account is marked signed out

#### Scenario: Refreshing screen is not judged

- **WHEN** the Usage tab shows the cost block without plan windows but still shows "Refreshing…"
- **THEN** the account is not marked signed out

#### Scenario: Healthy account is not misread

- **WHEN** the Usage tab renders the session cost block and then the "Current session" window within 3 seconds
- **THEN** the reading is parsed and stored and the account is not marked signed out

### Requirement: Each Claude account carries a health state

The system SHALL keep an in-memory health state per Claude account beside its usage cache:

- `ok`, the default;
- `signed_out`, with the time it was first observed;
- `unreadable`, entered after 3 consecutive probe failures with no successful reading, with the time of the first failure in the streak.

A pre-spawn fresh read abandoned at its wait cap SHALL NOT count as a failure. Any successful probe reading SHALL reset the account's health to `ok` and its failure count to 0. A live bridge measurement SHALL do the same only when it was measured after the current non-ok state, or the current failure streak, began; an older one (a session measured before the credential broke) SHALL leave the state as it is. Likewise, a fresh bridge measurement SHALL stand in for (skip) a scheduled or re-check probe only when it would itself restore the account by that rule; an older one SHALL NOT stop the probe from re-checking a non-ok account. Bridge recovery is applied, and logged, the next time the account's health is read. Each health transition SHALL be logged once, via slog at WARN for entering a non-ok state and INFO for returning to ok, naming the account. An unchanged state SHALL NOT be logged again. Health SHALL NOT be persisted: after a daemon restart every account starts `ok`.

#### Scenario: Three failures make an account unreadable

- **WHEN** an account's probe fails three times in a row with no reading in between
- **THEN** its health is `unreadable` with the time of the first of those failures

#### Scenario: A reading restores health

- **WHEN** a `signed_out` or `unreadable` account gets a successful probe reading, or a bridge rate-limit measurement taken after it became non-ok
- **THEN** its health returns to `ok` and the recovery is logged once

#### Scenario: An older bridge measurement does not clear a sign-out

- **WHEN** an account is marked signed out and its newest bridge measurement was taken before that
- **THEN** its health stays `signed_out`, and the next probe of the account runs instead of being skipped

#### Scenario: Abandoned pre-spawn read is not a failure

- **WHEN** a pre-spawn fresh read for an account is abandoned at its 5-second cap
- **THEN** the account's consecutive-failure count is unchanged

### Requirement: A live session's sign-in notice marks its account signed out

For each running Claude-family session, the daemon's REST idle watcher SHALL check the session tail it already read that tick for Claude Code's sign-in notice, matched by its shape rather than exact wording: a short status line (at most 120 characters, whitespace ignored) in which a `·` separator is followed directly by `run /login` or `Please run /login`, with only whitespace between, as in "Not logged in · run /login", "Login expired · Please run /login" or "Invalid API key · Please run /login". Prose that merely mentions `run /login` SHALL NOT match. A tail mentioning `run /login` SHALL be confirmed on the rendered screen: a notice-shaped row must be among its last 8 non-blank rows (the footer, the composer and the last assistant line), so conversation history that quotes it does not count. When the notice is confirmed on 2 consecutive ticks, the daemon SHALL mark the session's account (the task's account, normalized) `signed_out`. The check SHALL NOT add any extra session-log reads.

The check runs only when the REST API is enabled (`api.enabled`); without it, sign-out is learned from the probe alone.

A live session that hits a usage limit SHALL continue to be learned through its bridge rate-limit measurement, stored as that account's reading.

#### Scenario: Session reports login expired

- **WHEN** a running session on account `personal` shows "Login expired · Please run /login" on two consecutive ticks
- **THEN** `personal` is marked signed out before its next scheduled probe

#### Scenario: Quoted notice in history is ignored

- **WHEN** a session's earlier output quotes "Not logged in · run /login" and more than 8 non-blank rows of later output follow it
- **THEN** the account's health is unchanged

#### Scenario: Prose describing the notice's shape does not match

- **WHEN** a session's last row is prose naming the separator and the login command with other words between them
- **THEN** the account is not marked signed out

#### Scenario: One-tick match is ignored

- **WHEN** the notice appears on one tick and is gone on the next
- **THEN** the account's health is unchanged

#### Scenario: Limit hit is learned from the bridge

- **WHEN** a live session on an account reports a five-hour rate-limit window at 100% through the bridge
- **THEN** that account's cached reading is 100% and routing treats it as over threshold

### Requirement: Accounts signed in to the same Claude login are flagged

Before each probe round, the daemon SHALL read each probed Claude account's signed-in identity: the `oauthAccount` account and organization IDs in the account's `.claude.json`. It SHALL NOT read any credential or token.

When two or more Argus accounts resolve to the same identity:

- the first in account order (the configured default account, then the `default` account, then names sorted) SHALL keep it;
- each later one SHALL have health `duplicate`, naming the account it duplicates;
- a `duplicate` account SHALL NOT be probed, so another login's usage is never recorded under its name;
- a live bridge reading SHALL NOT clear `duplicate`.

An account whose identity cannot be read (no file, no `oauthAccount`, a partly written file) SHALL be left as it is. If it held an identity before, that last known identity SHALL still claim ownership for the round, so an account sharing it stays `duplicate`.

The state SHALL clear on the first round in which the identities differ again. An account whose identity differs from the one last seen SHALL be logged once at WARN level, naming the account. The log line SHALL include only truncated IDs.

#### Scenario: Both accounts signed in to work

- **WHEN** `default` and `personal` both have the same account and organization IDs in their `.claude.json`
- **THEN** `personal` is `duplicate` of `default`, is not probed, and keeps no new reading

#### Scenario: Re-login to the right account clears the flag

- **WHEN** `personal` is `duplicate` and the next round reads a different identity for it
- **THEN** its health returns to `ok`, it is probed, and the identity change is logged once

#### Scenario: Unreadable owner keeps the duplicate flagged

- **WHEN** `personal` is `duplicate` of `default` and `default`'s `.claude.json` cannot be parsed on the next round
- **THEN** `personal` stays `duplicate` of `default`

#### Scenario: Unknown identity is not a duplicate

- **WHEN** an account's `.claude.json` is missing or has no `oauthAccount`
- **THEN** its health is unchanged by the identity check
### Requirement: PTY owner quota handoff
The daemon SHALL publish bounded, identity-scoped quota snapshots for an opted-in launch policy. Each window SHALL retain its percent, measurement time and reset or freshness deadline. The actual PTY owner SHALL recheck stock Pi OAuth and the exact model before a routed fresh launch, and SHALL NOT fall back to API-key billing. Explicit default-account attestation SHALL be required; named accounts are not supported in this rollout. Native launches and routed Pi launches on the same identity SHALL share the launch owner's optional burst guard, separate from measured usage.

#### Scenario: A launch reply is lost
- **WHEN** a client cannot determine whether the owner started its session
- **THEN** the reservation SHALL remain with the actual owner until completion, later qualifying usage evidence, or its bounded hold; the caller SHALL NOT undo it merely because it timed out

