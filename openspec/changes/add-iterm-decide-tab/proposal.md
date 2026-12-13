## Why

Aaron runs the Argus TUI inside iTerm2, and iTerm2 3.6 now hosts a real web browser (the iTerm2 Browser Plugin) in its own tabs. Opening the Takk Decide board there keeps the full board one keystroke away in the same app as Argus, instead of bouncing to Safari or Chrome.

## What Changes

- When the local TUI runs inside iTerm2 on macOS and the iTerm2 Browser Plugin is installed, the board Decide launch (`o`, the Tasks board, and the command palette, which all share one opener) opens Decide in an iTerm2 browser tab next to the Argus tab and brings that tab to the front.
- A later launch replaces that board tab in place with a fresh one-time launch, so Argus keeps exactly one board tab per window, including a tab left by an earlier Argus run.
- Any failure (iTerm2 or the plugin missing, API disabled or denied, or more than about 1.5 seconds) falls back to the existing default-browser opener, including its tab reuse, with the original launch URL.
- A new Go package speaks iTerm2's local API (websocket over its private Unix socket, protobuf messages, AppleScript cookie) with no Python and no new module dependency.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `board-decision-page`: the shared native Decide opener gains an iTerm2 browser-tab path ahead of the existing default-browser tab reuse.

## Impact

- **Code:** `internal/decidelaunch` (routing and fallback), a new `internal/itermapi` package (iTerm2 API client), and `internal/tui/heraboard.go` (unchanged call site; status text only if needed).
- **Dependencies:** none added. Protobuf framing uses the standard library, and the websocket uses the existing `github.com/coder/websocket`.
- **Systems:** iTerm2 3.6+ with the Browser Plugin installed (an Applications folder or anywhere Launch Services knows its bundle id) and its Python API setting enabled. The first launch may show iTerm2's API permission prompt and its per-site browser permission for `127.0.0.1`.
- **Frontends:** TUI only. The web SPA and the macOS app are not terminal hosts, so this is an intentional non-goal for them, not a follow-up. Remote TUI already cannot open Decide.
