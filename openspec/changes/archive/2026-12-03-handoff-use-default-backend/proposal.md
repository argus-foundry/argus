## Why

`/argus-handoff` creates a task without selecting a backend. Ordinary MCP task routing may then choose a project backend or a usage tier instead of the backend selected as Argus's global default.

## What Changes

- Make the bundled handoff skill request the current global default backend for each new handoff task without a `backend=<name>` override, in both direct and KB modes.
- Add an opt-in `use_default_backend` flag to MCP `task_create`. Resolve it from the daemon's effective config at creation, not from the caller's backend or a setting copied into the prompt. A concrete default pins the backend; `dynamic` still routes by usage.
- Preserve caller/account inheritance and validation, sandbox handling, duplicate-name retries, and the `no-task` path. An incompatible inherited account should surface an error rather than silently switching backends or logins.

## Non-Goals and Frontend Parity

No change to ordinary task routing or to account-move and recycle handoffs. This flag is specific to MCP task creation; it does not change the REST contract or the TUI, web, or macOS task forms. The bundled skill uses the same behavior whether its agent session was opened from TUI, web, or macOS.
