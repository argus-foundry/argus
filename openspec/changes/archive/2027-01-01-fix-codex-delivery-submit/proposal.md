## Why

Hera messages to Codex sessions often sit typed but unsent until Aaron presses Enter. Argus types the text as raw characters; Codex treats a fast run of characters as a paste and turns an Enter that follows closely into a new line. Argus then sees the screen redraw, logs "delivery submitted" and never retries.

On 2026-12-31, message 80160 was logged as submitted 47 seconds before Codex started a turn, 80130 ten minutes before, and 80002 nine minutes before. Against codex-cli 0.177.4 with a fake model server, the first Enter submitted 1 of 18 messages typed raw and 17 of 18 sent as a bracketed paste.

## What Changes

- Argus sends messages to Codex as an explicit bracketed paste, so the Enter that follows submits.
- After Enter, Argus checks that the message left Codex's input box. If it is still there, Argus presses Enter again instead of recording success.
- A delivery whose text is already waiting in the box is finished with Enter alone, never typed twice.
- Claude delivery and every other backend are unchanged.

## Capabilities

### New Capabilities

### Modified Capabilities

- `reliable-pane-delivery`: how text is typed into Codex, and what counts as submitted there.

## Impact

`internal/notify`, `internal/agent` (backend registry and screen renderer), and notifier wiring in `internal/daemon` and `cmd/argus`. Needs a daemon restart only; running agents keep going. No REST, TUI, web or macOS change.
