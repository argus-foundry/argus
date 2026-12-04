## Why

Pi 1.8 defaults to a full-screen interactive UI. It paints into the alternate screen and owns its transcript scrolling, unlike Claude's normal line-oriented terminal output. An isolated PTY run confirmed that default-mode Pi enters the alternate screen and enables SGR mouse input. Pi handles unmodified Page Up and Page Down itself, but Hera intercepts both before they can reach the agent. Its Page Up displays a notice and its Page Down is consumed as local scrollback.

## What Changes

- In focused Hera terminal panes, deliver unmodified Page Up and Page Down to a live alternate-screen agent through the normal PTY key path. Make the decision from the active screen and session liveness, not the backend name.
- Keep main-screen scrollback, modified-key behavior, and replay-only alternate-screen guards unchanged. The classic agent view already forwards plain Page Up and Page Down by default; its local scrollback shortcuts and existing mouse routing remain unchanged.
- Document the distinction in Hera help and the README.

## Impact and Non-Goals

- Affected capability: `terminal-rendering`. This is local Projects (Hera) keyboard routing only. The REST-only `--remote` TUI has no Hera terminal bindings. No REST, daemon, or PTY data changes. The web and macOS terminals do not use Hera's key interception; no equivalent client change is required for this fix.
- **Pi regular-mode redraw investigation** is separate: an isolated run with `--tui-mode regular` confirmed that resizing emits erase-saved-lines (CSI 3 J) as part of a full redraw. Do not strip those bytes or force Pi into regular mode. There is no attempt here to synthesize historical scrollback from a finished full-screen recording or change how the mouse wheel is handled.
