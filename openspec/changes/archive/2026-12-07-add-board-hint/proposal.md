## Why

Takk v1.3.0 reminds an agent of the board on turns the person did not start. Argus sessions disable the standalone Takk plugin, so they never get that hint, and a question or report from an unattended Argus agent can sit unseen in chat.

## What Changes

- Argus ships a second Claude Code mod, `argus-hint`, loaded beside `argus-bridge` into Claude-family sessions. On an automated turn it can attach "Consider using the Argus board if it makes sense to do so." plus a short reason.
- The rules are a port of Takk's `plugin/hooks/hint.ts`, with one addition: text Argus itself types into a session counts as automated, although Claude Code records it as the person typing.
- New `[board.hint]` config: `enabled` (default true), `turns` (default 3), `away_minutes` (default 5).
- Each hint is logged by the daemon, without message text, through a new `POST /api/tasks/{id}/bridge/hint`.

## Capabilities

### New Capabilities

- `board-hint`: when and how an unattended Argus agent is reminded of the board.

## Non-Goals

- Codex and every other non-Claude backend (named follow-up: `board-hint-non-claude`).
- Hinting during a running turn, blocking, or posting for the agent.
- A Settings UI for the thresholds (config.toml only; no client surface changes in the TUI, web or macOS apps).
- Marking the remaining unprefixed text Argus can type (the graduation orientation, a coordinator budget nudge that fell back to the PTY, the TUI `B` bounce instruction, MCP `task_send_input`, and task launch prompts that do not start `[argus]`); these count as the person.

## Impact

`internal/bridgemod`, `internal/agent` (launch flag and env), `internal/config`, `internal/api` (one endpoint), `internal/daemon/surface.go` (spawn surface bump; a supervisor restart is needed to pick the mod up).
