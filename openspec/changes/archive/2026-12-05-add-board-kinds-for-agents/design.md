## Context

Agents inside Argus reach the board only through `hera_board_*` (internal/mcp/hera_board.go). Takk's kind management (v0.10.0) is installation-wide: the owner's on/off switch and guidance apply to every board; each board either follows the default list (the `kinds` setting plus kinds added in Settings) or has its own explicit list.

## Decisions

- **Live read through the adapter.** `hera_board_kinds` calls Takk's `GET /boards/{id}/kinds`, so it shows exactly what a post will accept. A caller with no board yet (a standalone task before its first post) reads any existing board, since the switches are installation-wide.
- **No local kind validation beyond shape.** Argus accepts the five built-in keys plus any `namespace/name` key and lets Takk decide. A custom kind has the same shape as an FYI (subject and body), so no per-kind field mapping exists in Argus.
- **Verbatim rejection.** The adapter wraps Takk's 400 message into the board-invalid error when the message concerns a kind, so "kind X is turned off in Settings > Kinds" reaches the agent.
- **Orientation is a spawn-time snapshot.** `agent.SetBoardKindsProvider` is a single seam that the daemon fills; the orientation functions append the section. Nothing is cached, and a disabled, unavailable or empty board yields no section and no error. The text says the list is fixed at spawn and points to `hera_board_kinds`.
- **Default list over explicit lists.** Argus used to write each board's list (`enableTaskKind`), which freezes it. The daemon now puts `argus/task` in `embed.Settings.EnabledKinds`, so new boards follow the default list. `enableTaskKind` still writes the list for a board whose list lacks the kind, and always grants the human membership. Existing boards keep their frozen lists: Takk offers no reset, so those boards show new custom kinds only after Takk adds a reset or the board is recreated.
- **409 on publish.** Takk returns 409 both for "version already published" (benign, ignored as before) and, from v0.10.0, for a key the human created in Settings. The second carries the text "managed in Settings"; Argus logs a plain error naming Settings > Kinds and leaves the board unavailable until the human deletes the kind and the daemon restarts.

## Risks

- The orientation snapshot goes stale if the human edits kinds after spawn; the section says so and names the tool.
- Frozen legacy boards (above).

## Update: Takk v0.11.0

v0.11.0 adds `ResetBoardKinds`/`follows_default`. This change now also resets legacy Argus-pinned boards once at startup (see the board-service requirement "Boards Argus pinned follow the default kind list"), replacing the frozen-boards limitation above.
