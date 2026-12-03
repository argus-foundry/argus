# Choose the backend for an Argus handoff

## Why

A handoff starts a fresh agent session. The caller currently has no way to choose that session's backend through `argus-handoff`, even though regular task creation already supports backend selection.

## What changes

- Accept a standalone `backend=<name>` argument in `argus-handoff`. For example, `/argus-handoff project=argus backend=codex` selects the configured `codex` backend for the new task.
- Expose an optional `backend` string on MCP `task_create` and pass it through headless creation. Accept configured backend names and the existing `dynamic` selector. Omission keeps the current routing behavior.
- Report unknown backends before creating a worktree. Use the existing account compatibility and sandbox checks, and preserve the backend selection on duplicate-name retries.

## Scope

This changes the builtin skill and the MCP creation path. REST task creation already accepts a backend. The TUI, web and macOS clients already support backend selection, so this change requires no frontend or REST changes.
