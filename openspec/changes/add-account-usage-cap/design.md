## Context

On 2026-12-02 the `personal` Claude account hit 100%. Aaron's daughter also studies on that account, so a full account blocks her. Routing already has a per-tier `threshold_pct`, set to 50 for personal, but it only steers *unpinned* new tasks, and it is a preference rather than a limit:

- 24 tasks were live on personal, most of them pinned (`account_routed=0`): the resident, several Sketch coordinators whose workers inherit the pin, and the History project via `project_accounts`.
- When every tier is over its threshold, headroom routing deliberately picks the least-used tier anyway, which can still be personal.

The goal is a real, configurable ceiling. Aaron's decisions (2026-12-02):

- **Running sessions are left alone.** The cap governs only *new* work.
- **The feature knows nothing about who the account belongs to.** It only knows "this account's cap is hit".
- **Pinned or explicit work interrupts and asks.** When new work would start on a capped account, Argus asks: move it to another account, or proceed. Proceeding is always allowed, so Argus can still be used for personal work on purpose.
- **Configured, default none.** No account has a cap unless one is set.

## Goals / Non-Goals

**Goals:**

- A per-account usage cap in config. No cap is the default.
- Automatic routing never picks a capped account while an uncapped option exists.
- New work that lands on a capped account for any other reason (pin, project mapping, inherited pin, explicit choice, or every option capped) stops before any side effect. The human chooses to move it or proceed.
- One choke point (`agent.CreateAndStart`), so every creation path behaves the same.

**Non-Goals:**

- Stopping, pausing, or moving running sessions when an account crosses its cap.
- Checking resumes, restarts, recycles, or explicit account moves of existing tasks. These are not new work.
- Usage outside Argus, such as Claude used directly with `~/.claude-personal` or claude.ai in a browser. Argus cannot see or limit it.
- A Settings UI editor for caps. v1 is config.toml only. Named follow-up: `account-usage-cap-settings-ui`.
- An over-cap answer for hera plan-DAG nodes the gater materializes. They reuse the existing materialize-failure ping to the coordinator, and the coordinator can spawn directly with `over_cap`. Named follow-up: `plan-node-over-cap`.

## Decisions

### D1. Config shape: a top-level `[account_usage_caps]` table

```toml
[account_usage_caps]
personal = 90
```

- Keys are account names, including the reserved `default`. Values are whole percentages from 1 to 100.
- A missing key means no cap. A value outside 1–100 is ignored with one logged warning (fail open: no cap, never a block).
- **Why a separate table, not a key in `[accounts.<name>]`:** `default` is reserved and cannot be declared as `[accounts.default]`, but it must be cappable too. Also, `internal/config/accounts.go` is in the supervisor spawn-surface manifest. The supervisor never needs caps, so keeping them out of that file avoids churning the spawn digest.

### D2. Measurement: reuse the routing reading

- An account is **capped** when its routing usage, including the spawn ledger's burst placeholder, is at or above its cap. Routing usage is the fuller of the valid five-hour and weekly windows, refreshed before every spawn, with last-known fallback.
- The ledger is included on purpose: a burst of spawns is exactly what overshoots a cap between probes.
- An **unknown** reading is not capped. This fails open, consistent with routing, and logs `[usagecap] reading unknown; not enforcing`.
- Named Codex accounts have no account-scoped reading today, so they are never capped. This is documented, not hidden.

### D3. Routing: capped accounts are removed from the candidate set

- Before strategy ranking (both `ordered` and `headroom`), tiers whose account is capped are dropped. That covers the least-used fallback and step 3, "best overall on any backend".
- `auto` account-move targets (`PickMoveTarget`) skip capped accounts in the same way.
- If removing capped tiers leaves nothing, routing falls back to today's behavior over the full set, and the landing check (D4) then asks.

### D4. Landing check in `CreateAndStart`

- Once backend and account are resolved, and before any side effect (worktree, DB row, spawn-ledger reservation), `CreateAndStart` checks whether the final account is capped.
- If it is capped and `CreateInput.OverCap != "proceed"`, it returns `*agent.AccountOverCapError{Account, UsagePct, CapPct, Window, Suggested}`. `Suggested` is the least-used uncapped account the backend supports, chosen by the existing move picker. It is empty when none exists.
- Proceeding keeps the task on the capped account, unchanged. The check is per creation and is not remembered. A coordinator that proceeded on personal is asked again when it spawns its next worker on personal.
- Moving means retrying with `Account = Suggested`. The retry stores the task as routed (`account_routed=true`), so its children route normally instead of inheriting a pin to the suggested account.

### D5. How each surface asks

| Surface | How it asks |
| --- | --- |
| TUI new-task form, Hera new coordinator, TUI spawn | Modal: "Personal is at 92% of its 90% cap (weekly)." Buttons: **Move to Default** (hidden when there is no suggestion), **Proceed on Personal**, **Cancel**. |
| REST `POST /api/tasks` (web, macOS, remote TUI) | `409` with `{"error":"account_over_cap","account","usage_pct","cap_pct","window","suggested"}`. The request accepts `"over_cap":"proceed"`. |
| Web new-task form | Same three-choice confirm as the TUI, then re-submits. |
| macOS new-task sheet | Same three-choice alert, then re-submits. |
| MCP `task_create`, `hera_spawn_worker`, `hera_new_orchestrator` | Tool error text: `account "personal" is at 92% of its 90% usage cap (weekly). Ask the human before retrying: move to "default" (retry with account="default") or proceed (retry with over_cap="proceed"). Do not choose for them.` These tools gain an `over_cap` parameter. |
| Scheduled runs | Nobody is present to ask. The run is skipped, logged, and a push notification names the account and the schedule. |

The MCP wording tells the agent to ask the human, so a coordinator puts the question on its board through its normal decision flow.

## Alternatives considered

1. **Hard block with no override.** Rejected: Aaron explicitly wants to keep using Argus for personal work on purpose.
2. **Hold the task as pending and post a board decision that starts it on answer.** Gives a nicer headless flow, but needs a new held-task lifecycle, a board-answer → start bridge, and timeout semantics. Returning the error to the calling agent reuses the decision flow coordinators already have. YAGNI.
3. **Raise routing `threshold_pct` semantics into a hard limit.** Rejected: threshold is per tier rather than per account, it is a ranking preference by design ("least-used over threshold" is a documented contract), and it never touches pinned work.

## Risks / Trade-offs

- **Overshoot between readings.** Usage that running sessions spend after the cap is hit is not limited (Aaron chose this), and readings are up to 5 minutes old. A cap of 90 leaves some margin, but this is not a guarantee against 100%. The design says so.
- **Unknown readings fail open.** A broken probe means no enforcement. Mitigation: a logged warning, plus fresh-before-spawn reads.
- **Repeated asks.** Each worker spawn under a coordinator pinned to a capped account asks again. This is accepted, because the whole point is to interrupt. Aaron can move the coordinator itself with `task_move_account`.

## Discovery findings

- Every fresh task goes through `agent.CreateAndStart` → `resolveTaskAccount` (`internal/agent/create.go`), so one check covers TUI, REST, MCP, hera, and schedules.
- `backendtier.ResolveChoice` (`internal/backendtier/choice.go`) owns tier ranking. Editing it trips `TestSupervisorSurfaceDigest/spawn`, which needs a digest-only re-record and no protocol bump.
- `agent.PickMoveTarget` (`internal/agent/accountusage.go`) already selects the least-used account for a backend. It is reused for `Suggested`.

## Acceptance criteria

**Config**

- It should apply no cap to an account absent from `[account_usage_caps]`.
- It should ignore an out-of-range cap value, logging a warning rather than blocking.

**Routing**

- It should skip a capped account's tier when an uncapped tier exists, in both strategies.
- It should never return a capped account from the least-used fallback while an uncapped account exists.
- It should not treat an account with an unknown reading as capped.

**Landing check**

- It should refuse new work whose resolved account is capped, before creating a worktree or task row, naming the account, usage, cap, window, and a suggested account.
- It should create the task on the capped account when the request says `over_cap = proceed`.
- It should apply the check to pinned, project-mapped, inherited, and explicit accounts alike.
- It should not check resumes, restarts, or account moves of existing tasks.

**Surfaces**

- It should show the TUI three-choice modal and retry according to the button pressed.
- It should return HTTP 409 with the cap details from `POST /api/tasks`, and accept `over_cap: "proceed"`.
- It should return MCP tool error text instructing the agent to ask the human, and accept `over_cap: "proceed"`.
- It should skip a scheduled run and push a notification when its account is capped.

## Migration Plan

None. Without `[account_usage_caps]`, behavior is unchanged. Aaron adds `personal = 90` to `~/.argus/config.toml` after deploy. A daemon restart picks it up (config.toml is live-reloaded by mtime).

## Open Questions

None.
