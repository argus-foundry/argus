## Why

Takk v1.6.0 lets people see what changed in a board item they have already reviewed and redact a previous version that contains sensitive text. Argus needs to expose those controls in Decide and let authors explain, reopen or redact an edit.

## What changes

- Pin embedded Takk to v1.6.0 and forward its comparison script, item comparison route and reviewer redaction request in Decide.
- Let `hera_board_update` accept `change_note`, explicitly reopen an eligible answered decision with `reopen_answered` and redact a previous version with `redact_previous`.

## Capabilities

### Modified capabilities

- `board-service` gains the Decide comparison and redaction routes and the Hera update arguments.

## Impact

The embedded module, Hera board MCP tool, board adapter and Decide proxy change. Web Decide and the TUI's browser launch use the same proxy.
