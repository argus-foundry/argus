## Why

Agents in Argus tasks reach for the `mcp__claude-in-chrome__*` tools, which drive the human's real Chrome: they steal focus and leave tabs behind. Playwright is the preferred browser, and written guidance alone has not stopped them (board decision #1444).

## What Changes

- Argus adds a per-launch `PreToolUse` hook (`argus chrome-hook`) to every Claude session it spawns. Inside an Argus task it denies claude-in-chrome calls and names the Playwright equivalent.
- The hook rides the inline `--settings` JSON (argv), shared with the standalone Takk plugin switch and the resident policy, so a sandboxed agent cannot edit it.
- Human escape hatch: `[chrome] allow_tasks = ["<task id>"]` in `~/.argus/config.toml`, read on every call. `[chrome] redirect = false` turns the feature off.

## Non-Goals

- Settings/REST controls in the TUI, web or macOS app (named follow-up `chrome-redirect-settings-controls`). The grant is deliberately file-only: no API an agent can call may set it.
- Non-Claude backends (they do not load claude-in-chrome).
- Blocking other routes to Chrome (AppleScript, `open`), or stopping an unsandboxed agent that edits `config.toml`.
