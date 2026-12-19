## Why

agy's `--dangerously-skip-permissions` does not override the saved `Tool Permission` setting: with the default `request-review`, bypass-active agy tasks still stop for file-edit review. Setting `toolPermission` to `always-proceed` for the session is the closest agy has to Claude/Codex yolo mode.

## What Changes

- bypass-active for antigravity now injects `--dangerously-skip-permissions --settings '{"toolPermission":"always-proceed"}'` (session-only; nothing saved to agy's settings).
- Other modes and the hand-edited-flag-wins rule are unchanged.

## Capabilities

### Modified Capabilities

- `agent-execution`: Antigravity command construction.

## Impact

- `internal/agent/backends.go`, `internal/agent/backends_test.go`, README backend table.
- An org-level admin ceiling can still cap the effective mode (e.g. to `proceed-in-sandbox`); agy applies the cap silently, so this is best-effort.
- No REST/wire change; TUI, web and macOS clients unaffected.
