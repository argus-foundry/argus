## MODIFIED Requirements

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

## ADDED Requirements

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
