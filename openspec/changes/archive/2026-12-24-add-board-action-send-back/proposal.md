## Why

Takk adds "Send back" on Actions (argus-foundry/takk#102): the human returns an action with a reason, it enters a non-terminal `returned` state, and it waits for its agent. Argus reads Takk through its own projection, so without changes a sent-back action loses its reason, vanishes from counts that only add Open and Deferred, can be archived as done, and tells the agent nothing useful.

## What Changes

- Carry the sent-back state, reason, annotations and image count through the board projection, and treat a sent-back item as quiet for human attention.
- Count returned items wherever Argus decides a board is empty, blocks an archive or verifies a migration.
- The agent notice says plainly that the action was sent back and is NOT done, with the reason, annotations, images and next steps.
- Agents withdraw a sent-back action with outcome `dropped`; `hera_board_resolve` with no outcome on a sent-back action is rejected.
- Archive closes a sent-back action with Takk `dismiss`, never `done`.
- Argus's response validation accepts `send_back` with a required reason.
- TUI: show the state and reason, hide Defer, add a Send back key with a required reason.
- macOS and web inbox: show the state and reason, hide Defer, and remove the Dismiss control Argus rejects for actions and todos.
- The deploy rollback restores the board store when the new build upgraded its schema.

## Non-Goals

- A Send back control in the macOS app and the web inbox. Neither offers Done on actions, so they display the state only. Sending back from either goes through Decide.
- Image attachments on a send back from the TUI. Images are added in Decide.

## Impact

`internal/db`, `internal/board`, `internal/board/migrate`, `internal/mcp`, `internal/hera`, `internal/tui`, `macos/`, `web-workspace/`, `internal/skills/builtin/hera`, `scripts/deploy-takk-board.sh`, `go.mod` (Takk pin).
