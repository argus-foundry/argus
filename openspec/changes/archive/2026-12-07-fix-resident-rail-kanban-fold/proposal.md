## Why

The Solo tab sometimes shows an empty rail with only a folded "Active (1)" header and "No active session" in both panes. The Solo view and the Projects tab share one rail. That rail expands only the kanban group the Projects tab last focused. When Projects was focused on Backlog, Blocked or Done, the Solo team's Active group stayed folded, no row was selectable, and nothing was bound to the panes.

## What Changes

- In the resident view, the rail shows every kanban group's members whatever group the Projects tab had focused, so the standing team is always visible and its coordinator is bound.
- The Projects tab's own fold-to-focused-group behavior is unchanged.

## Capabilities

### New Capabilities

### Modified Capabilities

- `resident-tui`: the resident view's rail always shows the standing team.

## Impact

- `internal/tui/hera/rail.go`: the kanban group gate in `buildRows` also renders members when `neverCollapse` is set.
- TUI only. The web and macOS apps have no resident rail view (an existing named gap), so they need no change.
