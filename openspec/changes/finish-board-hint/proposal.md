## Why

The board hint (add-board-hint) has two gaps. Some text Argus sends into a session is still read as the person speaking, so a pending question looks answered. And only Claude sessions get the hint at all.

## What Changes

- Argus marks the text it originates with the `[argus] ` prefix at its source: REST `/notify` deliveries, the coordinator context-budget nudge, the TUI `B` bounce instruction, the cross-CLI handoff seed, launch prompts nobody typed (agent task creation, Hera spawns, plan-DAG nodes, schedules), and `task_send_input` when the caller is an Argus agent.
- Claude and Codex launches tag their MCP URL with `?agent=<task id>`, so `task_send_input` can tell an agent from a voice or other local caller. An agent's input is written with system origin and marked; every other caller's stays the person's.
- Codex sessions get the hint: when Argus delivers automated text to a Codex session and the same rules fire, the hint is appended to that line. The rules read the session's own rollout file.

## Capabilities

### Modified Capabilities

- `board-hint`: marking at the source, and delivery to Codex.

## Non-Goals

- OpenCode, Pi, omp, Antigravity, Cursor and custom commands get no hint: each needs its own session-history reader (named follow-up `board-hint-more-backends`).
- Their `task_send_input` calls are not tagged either (global MCP config, or a per-URL plugin cache for omp), so their input still reads as the person.
- Raw `POST /input` bytes are never rewritten; a script that wants to be read as automated uses `/notify` or `task_send_input`.
- `task_answer_prompt` answers and the `/pr` command typed by `task_pr_open` still read as the person.
- Launch prompts typed in a client, or created by an untagged caller, are the person's and stay unmarked.

## Impact

`internal/lastexchange`, `internal/boardhint` (new), `internal/agent` (family field, MCP URL, handoff seed), `internal/notify`, `internal/mcp`, `internal/api`, `internal/daemon`, `internal/tui`. The spawn surface changes, so a supervisor restart is needed for the MCP tag. No client surface changes in the TUI, web or macOS apps.
