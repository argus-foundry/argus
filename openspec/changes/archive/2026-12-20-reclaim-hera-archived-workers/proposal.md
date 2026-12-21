## Why

After a Hera coordinator archives a finished worker, Aaron still has to open the Cleanup popup to reclaim its worktree and branches. Coordinators should be able to reclaim their own team's landed work in the same workflow.

## What Changes

- Reclaim eligible Git resources after a successful named `hera_archive` and revisit previously archived workers in the caller's subtree on an archive sweep.
- Require positive merge evidence, a clean worktree, and a retired session. Keep handed-off branches until their PR is recorded as merged.
- Report reclaim outcomes and keep deferred work eligible for another sweep.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `hera-auto-archive` gains safe coordinator-initiated reclaim.
- `hera-coordination` updates orientation and skill guidance for safe reclaim and retry.

## Impact

The daemon's Hera MCP tool, shared merge-safety and reclaim helpers, and coordinator guidance are affected. The TUI, web, and macOS clients see the resulting task state through existing APIs.
