## Why

A sub-team created under a worker (an explicit `hera_orch_links` row) stays linked to that worker after the worker is nuked. The Hera rail ignores a link whose bridge worker is gone and shows the sub-team as its own team. Board navigation still follows the link, finds no bridge worker and leaves out the whole branch. Argus then hides the team's Takk board, and `o` on the team fails with "Could not open decisions; check the API in Settings". This happened live to two teams (Predictive-segments and program-transition) whose bridge workers under Frame-master were nuked.

## What Changes

- The Hera model treats an explicit link as absent when its bridge role or parent orchestrator is not in the model (nuked). The rail, board navigation, Decide visibility and the Takk navigation sync then all agree. The daemon's subtree walk (`SubtreeOrchIDs`) already ignores such links. No hera row is deleted, so nuke's zero-hard-delete rule is unchanged.
- An archived, but not nuked, bridge worker keeps today's behavior: the sub-team still nests under it, and board navigation still denies the branch.
- In the TUI, `o` on a board the daemon refuses as not visible shows "This team's board is hidden from the rail" instead of pointing at the API settings.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `board-service`: board identity mapping gains a scenario: a sub-team whose bridge worker was nuked maps to a visible top-level board, the same as on the rail. The TUI's browser launch names the not-visible refusal.

## Impact

- `internal/hera/model/model.go` (`BuildModel` link loading)
- `internal/tui/heraboard.go` (`openBoardDecisions` error mapping)
- Tests in `internal/hera/model`, `internal/api` (decision link for a nuked-bridge team) and `internal/tui`
- The REST surface is unchanged: the same endpoint now succeeds for these teams. Web and macOS use the same daemon navigation, so they pick up the fix with no client change.
