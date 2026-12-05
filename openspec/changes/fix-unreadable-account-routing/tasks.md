## 1. Probe classification and health (usage-budget-routing)

- [x] 1.1 Add `Health` state (ok / signed_out / unreadable, Since, Failures) per account in `internal/usagebudget`, with accessors and transition logging (WARN entering, INFO recovering, once per transition)
- [x] 1.2 Tests: three failures → unreadable; reading (probe and bridge) → ok; abandoned pre-spawn freshen does not count; restart starts ok
- [x] 1.3 Probe: detect the signed-out shape (Usage tab cost block without a plan window header within 3s) and the `run /login` notice; end the probe early and mark signed_out
- [x] 1.4 Tests from recorded screens: plan-less Usage tab (incident screen), "Not logged in" footer, healthy screen with delayed plan windows is not misread
- [x] 1.5 Timeout: log the last rendered screen (≤25 non-blank lines, ≤160 cols) once per failure streak; test bounds and once-per-streak

## 2. Live session detection (usage-budget-routing)

- [x] 2.1 In the daemon's per-tick running-session tail scan, check Claude-family sessions for the sign-in notice; 2-tick debounce per task; mark the task's normalized account signed_out
- [x] 2.2 Tests: two-tick match marks the account, one-tick match does not, non-Claude backends are ignored, no extra log reads
- [x] 2.3 Regression test: a bridge measurement with a 100% window is stored as that account's reading and resets health to ok

## 3. Routing (backend-tier-routing)

- [x] 3.1 `choice.go`: add the unreadable bucket below `over`; skip signed_out tiers with a log line; bypass recall for signed_out; return empty when all are skipped
- [x] 3.2 Ordered strategy skips signed_out tiers
- [x] 3.3 Tests for every scenario in the backend-tier-routing delta, including the incident case (default 54%/50 vs personal unreadable → default)

## 4. Resident (resident-agent)

- [x] 4.1 Treat signed_out like depleted in the resident account decision (`agent.DecideResidentAccount` / usable-account helper); unreadable is not depleted
- [x] 4.2 Tests: start skips a signed_out first entry; the auto switch leaves a signed_out account; every-listed-unusable counts signed_out

## 5. Surfacing (settings-view)

- [x] 5.1 Add `health` / `health_since` to `model.ClaudeUsageAccount` and fill them in `providerusage.Cached`; test omission when ok
- [x] 5.2 TUI Usage Limits: render the health line; test both states and the healthy case
- [x] 5.3 Web Settings: render the health line; bump `SW_VERSION`; workspace/static test if one exists for the usage panel
- [x] 5.4 README Reference: note the new `GET /api/usage` fields

## 6. Docs and gate

- [x] 6.1 Add gotchas to `context/knowledge/gotchas/usage-budget-routing.md`: the credential-rewrite incident, shape-over-string detection, abandoned-freshen exclusion, signed_out vs unreadable ranking; update the index row
- [ ] 6.2 `make pre-pr` clean
- [ ] 6.3 Archive the change in the PR (`openspec archive fix-unreadable-account-routing --yes`, `openspec validate --all --strict`)

## 7. Identity check (A)

- [x] 7.1 `usagebudget`: read each probed account's `oauthAccount` account/organization IDs from its `.claude.json` (never credentials); mark later duplicates `duplicate` (duplicate_of), skip their probes, clear when identities differ, WARN once on identity change with truncated IDs
- [x] 7.2 Tests: both-on-work duplicate, re-login clears, missing file/oauthAccount unchanged, bridge does not clear duplicate, duplicate not probed
- [x] 7.3 Routing, resident and Settings treat `duplicate` like `signed_out`, with `duplicate_of` in the snapshot and the TUI/web line; tests
- [x] 7.4 Gotcha update (the "undetected" bullet becomes the detection rule)

## 8. Review fixes

- [x] 8.1 A bridge measurement older than the current non-ok state no longer restores `ok`; test
- [x] 8.2 Timeout screen logged on the first timeout of every failure streak; test
- [x] 8.3 A "Refreshing…" or mid-frame Usage screen neither starts nor decides the plan-less wait; test
- [x] 8.4 Identity check reads files outside its lock, keeps an unreadable owner's last known login, and gives the configured default first claim; tests
- [x] 8.5 Live-session detection requires the exact notice phrases and confirms them in the rendered screen's last 8 rows; quoted-history test
- [x] 8.6 `auto` account moves skip signed-out and duplicate-login Claude accounts (`account-move` delta); test
- [x] 8.7 Resident notices: duplicate fallback wording, "cannot run on any listed account" board subject; test
- [x] 8.8 A manual resident move onto a signed-out or duplicate account triggers a one-time background re-check (`usagebudget.RecheckAccount`) before the automatic switch may undo it; tests for both outcomes
- [x] 8.9 Review loop 2: an older bridge reading no longer skips the probe of a non-ok account; a bridge reading after a failure streak began resets it; a health clear only applies to the state it read; the duplicate default account is not probed; the re-check stops with the daemon and has no outer deadline; TUI moves and the auto preview read daemon health (`agent.SetAccountHealthSource`); the live notice is matched by shape; tests
- [x] 8.10 Review loop 3: the notice shape requires the separator directly before the login command; the bridge health check and clear share one lock; a stale re-check never overwrites a newer one; tests
