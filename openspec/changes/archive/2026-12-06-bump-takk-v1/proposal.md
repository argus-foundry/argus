## Why

Argus embeds Takk v0.11.0. Takk v1.2.2 is the current release, on the first line with semantic-versioning guarantees for its REST, MCP, CLI and embed surfaces. Aaron approved the upgrade.

## What Changes

- Pin `github.com/argus-foundry/takk` v1.2.2. Its schema migrates in place on start (`boards.archived_at`, `board_events`, `onboarding.theme_baseline`).
- Takk can now archive boards. Argus keeps `embed.Options.AllowArchiveHostBoards` off, so its role and task boards cannot be archived from Decide; the Hera rail stays the only authority on board visibility.
- Adopt Takk's rule that a trigger on a blocking Action is a description: such a post is accepted and is not pending, where Argus used to reject it.
- Messages that point the human at Takk's Settings now name "Item types", the section's new label.

## Impact

- Code: `go.mod`, `go.sum`, `internal/db/board_work.go`, `internal/board/takk.go`, `internal/mcp/hera_board.go`.
- Data directory is unchanged: the daemon passes `~/.argus/takk` to `embed.New` explicitly, so v1.2.2's move of the standalone default folder to `~/.takk/data` does not reach Argus.
- Frontends: no Argus REST field changes, so the TUI, web app and macOS app need no change. The web app opens Takk's own Decide page, which picks up Takk's UI changes.

## Non-Goals

- Uppercase decision option ids and forwarding Takk's rejection messages (a separate change owns both).
- Offering board archive or restore in any Argus frontend.
