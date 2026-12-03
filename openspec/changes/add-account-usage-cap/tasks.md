**Design doc:** `openspec/changes/add-account-usage-cap/design.md`

## 1. Tests

- [ ] 1.1 Config tests: absent entry = no cap; `default` key accepted; out-of-range value ignored with one warning
- [ ] 1.2 `backendtier` tests: capped tier excluded under `ordered` and `headroom`, least-used fallback, and any-backend step; spawn-ledger placeholder counts toward the cap; unknown reading not capped; all-capped falls back to the full set
- [ ] 1.3 `agent` tests: `CreateAndStart` returns `*AccountOverCapError` before worktree/row/reservation for explicit, project, inherited, and routed accounts; `OverCap="proceed"` creates on the capped account; move retry stores `account_routed=true`; restart/resume/move paths unchecked; `PickMoveTarget` `auto` skips capped accounts
- [ ] 1.4 Surface tests: REST 409 body + `over_cap` field; MCP error text + `over_cap` param on all three tools; scheduler skip + push; TUI modal smoke test (three buttons, no-suggestion variant, retry per button); web workspace unit test for the confirm flow
- [ ] 1.5 Confirm every acceptance criterion in `design.md` has a failing test

## 2. Config and measurement

**Depends on:** Stage 1

- [ ] 2.1 Add `AccountUsageCaps map[string]int` (`[account_usage_caps]`) in a new `internal/config/usagecaps.go` (NOT `accounts.go`, which is on the spawn-surface manifest), with validation and a `CapFor(account) (int, bool)` helper
- [ ] 2.2 Add `backendtier.Capped(cfg, account) (Reading, cap int, capped bool)` using the routing reading + spawn ledger; log unknown readings once per account per hour as `[usagecap]` through both uxlog and slog

## 3. Routing exclusion

**Depends on:** Stage 2

- [ ] 3.1 Filter capped tiers in `ResolveChoice` before ranking (all strategies + step 3) with fallback to the full set when nothing remains; log exclusions
- [ ] 3.2 Make `PickMoveTarget`'s `auto` path skip capped accounts while an uncapped account exists
- [ ] 3.3 Re-record `TestSupervisorSurfaceDigest/spawn` (digest-only, no protocol bump)

## 4. Landing check

**Depends on:** Stage 2

- [ ] 4.1 Add `CreateInput.OverCap` and `AccountOverCapError` (+ `errors.As` helper); check after account resolution in `CreateAndStart`, before any side effect; compute `Suggested` via the uncapped move picker
- [ ] 4.2 Thread `OverCap` through the daemon create RPC / headless create input if they copy fields explicitly (supervisor sees only stamped tasks, so no supervisor change)

## 5. Surfaces

**Depends on:** Stage 4

- [ ] 5.1 REST `POST /api/tasks`: 409 mapping + `over_cap` field; README REST table
- [ ] 5.2 MCP `task_create`, `hera_spawn_worker`, `hera_new_orchestrator`: `over_cap` param in schema + decode structs; over-cap error text; README MCP table
- [ ] 5.3 Scheduler: skip + log + push notification on over-cap
- [ ] 5.4 TUI: over-cap modal (Move / Proceed / Cancel) on new-task form, Hera new coordinator, TUI spawn; retry off the UI goroutine; uxlog `[usagecap]` lines
- [ ] 5.5 Web new-task form confirm + re-submit; bump `SW_VERSION`
- [ ] 5.6 macOS new-task sheet alert + re-submit (`ArgusKit` decodes the 409 body); `make mac-test`

## 6. Docs and close-out

**Depends on:** Stages 3, 5

- [ ] 6.1 Add a gotchas bullet to `context/knowledge/gotchas/usage-budget-routing.md` (fail-open on unknown, ledger counts toward the cap, separate file to protect the spawn digest, overshoot from running sessions) and update the index row
- [ ] 6.2 Add `[account_usage_caps]` to the README Reference config section
- [ ] 6.3 `make pre-pr` green; `/ralph-review add-account-usage-cap`; archive the change into `openspec/specs/account-usage-cap/` in the same PR
