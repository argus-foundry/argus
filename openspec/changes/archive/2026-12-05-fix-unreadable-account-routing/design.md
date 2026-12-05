## Context

The usage probe (`internal/usagebudget`) runs `claude -- /usage` in a headless PTY per account every 5 minutes and before spawns, with a 5-second cap. It parses the "Current session" and "Current week (all models)" sections. Anything else — timeout, odd screen — leaves the cache untouched and logs a single line. Routing (`internal/backendtier/choice.go`) has three buckets under headroom:

1. `best`: known with room.
2. `unread`: no reading.
3. `over`: known over threshold.

It prefers them in that order. Last-known recall keeps a reading for up to 6 hours, and only until the reading's reset time.

Ground truth from the 2026-12-04 incident:

- **Credential rewrite:** the `personal` credential (keychain `Claude Code-credentials-09481619`) was rewritten 0.2s after the 07:12:46.919 probe started. The new credential has `expiresAt` = 0. Argus code never writes credentials, so Claude Code wrote it.
- **Probe screen:** afterwards `/usage` showed Settings → Usage with only "Session / Estimated cost $0.0000 / Usage: 0 input…" and a plugin footprint table. It had no plan windows.
- **Real sessions:** these showed `Not logged in · run /login` in the footer, and `Login expired · Please run /login` after the first prompt.
- **Routing:** the account sat in `unread` from about 13:07 onward, once the 100% reading's reset and the 6-hour recall had both passed. It was picked hourly.

## Goals / Non-Goals

**Goals:**

- A signed-out account is never chosen by automatic routing or the resident's automatic account choice.
- An account Argus cannot read ranks below accounts it can read, including ones over threshold.
- Argus learns of a sign-out from either the probe or a live session, within one probe interval at most.
- The next unknown probe screen is diagnosable from the daemon log alone.
- The user can see the account's state in Settings.

**Non-Goals:**

- Fixing or refreshing credentials. Argus never reads or writes token values.
- Auto-moving tasks already running on a signed-out account. That is a follow-up.
- macOS display (`macos-account-health` follow-up).
- Persisting health across daemon restarts. The first probe after a restart re-derives it.

## Decisions

### D1. Classify by screen shape first, notice text second

A signed-out probe screen is recognized by either signal:

- **Shape:** the Usage tab is selected and the session cost block ("Estimated cost" with "Total duration") has rendered, but no plan window header appears within a 3-second settle period after it.
- **Notice:** Claude Code's sign-in notice, matched case-insensitively on `run /login`. This covers both "Not logged in · run /login" and "Please run /login".

The shape signal follows the project rule to detect UI shape, not strings. The notice text is the corroborating fallback for screens that never reach the Usage tab, such as a sign-in prompt.

Alternative considered: reading the keychain credential's `expiresAt`. Rejected. It needs reading the secret blob, and it misses other ways a sign-in can break.

### D2. Health is a small per-account state beside the reading cache

```go
type Health struct {
	State    HealthState // ok | signed_out | unreadable
	Since    time.Time   // first observation of the current non-ok state
	Failures int         // consecutive probe failures without a reading
}
```

The state changes as follows:

- **Unreadable:** `unreadable` is entered at 3 consecutive failures, that is, 15 minutes at the 5-minute poll. Pre-spawn freshen attempts that hit the 5-second cap are not counted, because the cap abandons a probe rather than failing it.
- **Signed out:** `signed_out` is entered on one classified signed-out result, from the probe or from a live session.
- **Recovery:** any parsed reading (probe or bridge) for the account resets it to `ok`.

Signed-out is checked before failures are counted, so a signed-out result never counts as a failure.

### D3. Ranking under headroom

Order:

1. `best`
2. `unread` (healthy, never-read or recall expired)
3. `over`
4. `unhealthy` (`unreadable`)

`signed_out` is skipped like a misconfigured tier, with a log line naming the account and the reason. If every candidate is skipped, the result is empty and callers fall back to the existing default-backend precedence. An unreadable account still beats nothing. It only loses to accounts known to work.

Recall: `recallReading` is bypassed for `signed_out` only. An `unreadable` account keeps its recall: a recent real reading is better evidence than the failure streak, and recall still expires at reset or 6 hours.

Ordered strategy: `signed_out` is skipped; `unreadable` behaves as unknown, as it does today. This keeps `ordered` simple and documented.

### D4. Live-session detection reuses the daemon's existing tail scan

The daemon already scans running sessions' emulated screen tails each tick for needs-input detection. Running Claude-family sessions now also get the signed-out shape check:

- the sign-in notice in the rendered footer or the last assistant line;
- debounced to 2 consecutive ticks, to avoid a one-frame match while a user is typing `/login`.

A match marks the session's account `signed_out`, which is resolved from the task's account through `NormalizeAccount`. No new reads are added: the check runs on the tail already rendered for that tick.

Limit-hit learning already exists. A live session's bridge `session.measure` carries `rate_limits`, and a 100% window is stored as that account's reading, which the routing and the resident already treat as depleted. This change only adds a regression test asserting that path.

### D5. Timeout diagnostics

On a timeout the probe logs:

- the last rendered screen: plain text, at most 25 non-blank lines, each truncated to 160 columns;
- through slog, at WARN level, once per failure streak, so the log isn't flooded every 5 minutes.

Logged screens never contain credentials: the `/usage` screen shows usage and cost only. The dump is still limited to rendered screen text, never env or args.

### D6. Surfacing

`model.ClaudeUsageAccount` gains:

- `Health string` (`json:"health,omitempty"`), where empty means ok;
- `HealthSince string` (`json:"health_since,omitempty"`).

TUI Usage Limits renders, under the account:

- `Signed out — run /login (CLAUDE_CONFIG_DIR=<dir> claude)`, or
- `Usage unreadable since <local time>`.

Web Settings shows the same two strings. `SW_VERSION` is bumped.

## Risks / Trade-offs

- **The probe breaks while the account is healthy, so the account is under-used.** Mitigation: it still wins over having no account, recovers on the first good reading, and the timeout screen dump makes the cause visible.
- **A Claude Code UI change makes the shape check misfire and call a healthy account signed out.** Mitigation: the shape check requires the session cost block to have rendered *and* no plan window header after the settle period. A healthy subscription account always renders the plan windows. A live bridge reading also clears the state immediately.
- **A user typing "/login" in a session matches the notice.** Mitigation: the 2-tick debounce, plus a recovery path: the next good reading clears it.
- **The probe itself may trigger Claude Code's credential rewrite.** This is unproven: the timing is one sample. Not addressed here. It is noted as an open question.

## Open Questions

- Did the probe's own Claude Code launch cause the bad credential write, or was it a coincidental refresh? If it recurs, consider reducing probe frequency for accounts that recently hit 100%. This would be a follow-up, not a blocker.
