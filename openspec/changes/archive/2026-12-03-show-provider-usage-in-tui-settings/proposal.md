# Show provider usage in TUI Settings

## Why

The TUI status bar shows only the limit currently binding for Claude and does not show reset times. Users should be able to see the available windows and when they reset without starting a session or switching to the browser.

## What changes

- Add a read-only **Usage Limits** item to the Settings rail, using existing keyboard and mouse navigation.
- Show Claude Code's five-hour and weekly usage per configured Claude account, and Codex's default-account weekly usage. Show percent used and a local date/time when the reset is known.
- Read the daemon's existing cached measurements on entry and refresh while the category is visible. Release the UI thread during the read. Show unavailable data explicitly, without guessing percentages or reset times.
- Support the local daemon even if its HTTP API is disabled, via a cache-only daemon RPC. Remote TUI uses the existing authenticated `GET /api/usage`. Keep the REST response and web UI unchanged.

## Non-goals and frontend parity

- No new provider probes, extra quota use, routing changes, status-bar changes, or new keybindings.
- Codex five-hour and named-account windows are not currently exposed by the daemon's usage cache. Follow-up: `expand-codex-usage-windows`.
- Web already has this readout. macOS Settings remains the outstanding portion of `usage-display-tui-macos-parity`.

## Risks

A new TUI may connect to an older daemon, run in-process, or see stale or partial readings. The category must remain responsive and show unavailable data in those cases. A valid depleted Codex reading can have no known reset; its percentage still belongs on screen.
