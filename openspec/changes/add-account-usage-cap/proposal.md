## Why

On 2026-12-02 the `personal` Claude account hit 100%, which locked out a family member who also uses it. Routing's `threshold_pct` only steers unpinned new tasks and still picks an over-threshold account as a last resort, so Argus cannot hold an account below a ceiling today.

## What Changes

- New `[account_usage_caps]` config table: account name → maximum usage percent. Default: no caps.
- Automatic routing and `auto` account-move targets skip accounts at or over their cap while an uncapped option exists.
- New work whose resolved account is capped stops before any side effect and asks the human to **move** it to a suggested uncapped account or **proceed** anyway:
  - TUI, web, and macOS: a three-choice prompt.
  - REST: `409 account_over_cap` plus an `over_cap: "proceed"` field.
  - MCP `task_create` / `hera_spawn_worker` / `hera_new_orchestrator`: an instructive error plus an `over_cap` parameter.
  - Scheduled runs: skipped, with a push notification.
- Running sessions, resumes, restarts, and explicit account moves are unaffected.

## Capabilities

### New Capabilities

- `account-usage-cap`: per-account usage ceilings for new work, routing exclusion, and the move-or-proceed interruption across every creation surface.

### Modified Capabilities

(none. The routing exclusion is an additive constraint, specified in `account-usage-cap`.)

## Impact

- `internal/config` (new table + validation)
- `internal/backendtier/choice.go` (candidate filter; spawn digest re-record)
- `internal/agent/create.go`, `internal/agent/accountusage.go` (landing check, typed error, suggestion)
- `internal/tui` (modal), `internal/api` (409 + field) and `internal/api/static` (web confirm; `SW_VERSION` bump)
- `macos/` (alert)
- `internal/mcp` (parameter + error text), `internal/scheduler` (skip + push)
- README Reference config table
