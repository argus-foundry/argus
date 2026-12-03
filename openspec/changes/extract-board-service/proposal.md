## Why

Hera's board gives agents a durable place to surface decisions and follow-ups, but today it comes with Argus task identity, storage, and notification machinery. Delphi makes that workflow available to any agent while preserving Argus's existing boards and human controls.

## What changes

- Ship Delphi as a single Go daemon with local SQLite. The user's machine serves the versioned REST API, MCP, and the human board at `/decide`. Adopt it directly or through the `delphi` Claude Code plugin, which bundles MCP configuration, skills, and a board mod.
- Configure board ownership, item types and behaviors, and delivery. Ship decision, FYI, action, and todo presets with guidance for agents on when to use each. Permit API callers to register additional types with their own guidance and allow authorized agents to create and select explicit boards.
- Wake Claude sessions through the board mod. In other standalone sessions, including Codex, agents pull through MCP using the bundled skill and supported host hooks. Argus continues to wake its own sessions through its existing Hera path.
- Complete and try the standalone service before starting the Argus integration. Plan that cutover separately. The Argus design preserves existing board identities, history, notices, REST and MCP facade, and specialized Task and resident approval behavior.

## Capabilities

### New capabilities

None in Argus. Delphi's product contract is outlined in the design and will be specified in the public `argus-foundry/delphi` repository.

### Modified capabilities

- `coordinator-board` gains hosted persistence, a cutover and recovery contract, and external board event delivery.
- `board-decision-page` gains hosted data behind the existing Argus Decide page and scoped session.
- `resident-approvals` gains service-backed presentation and a defined failure boundary around Argus's approval authority.
- `hera-auto-archive` checks hosted board state and reconciles FYI forwarding and handed-off PR notices across service boundaries.

## Impact

- Argus daemon, Hera REST and MCP handlers, TUI data access, board persistence and migration, notification replay, archive and recovery, Task evidence, and resident approval synchronization.
- Argus TUI, web/PWA, and macOS retain their existing board entry points and client contracts. The new service credentials live in the daemon.
- Operators provision and configure Delphi before Argus cutover. The `delphi` binary and plugin marketplace ship from `argus-foundry/delphi`.
