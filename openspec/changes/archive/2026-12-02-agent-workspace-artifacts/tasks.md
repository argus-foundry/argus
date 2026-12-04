## Implementation
- [x] Add virtual artifact rows to `internal/tui/gitpanel/fileexplorer.go` and distinguish the folder by glyph and theme color, not by a synthetic git path.
- [x] Wire task-scoped asynchronous manifest refresh in `internal/tui/`, independent of git; fence stale results, preserve selection, and log refresh outcomes with uxlog.
- [x] Route the existing row activation to folder expansion or the selected artifact in the existing viewer; keep git diff and worktree actions scoped to file rows. Update help text and the README reference.
- [x] Add widget and TUI integration tests for artifact-only and mixed lists, refresh, task-switch isolation, and activation; record the invariants in the relevant gotchas.
- [x] Run focused tests and the repo test suite; archive this change alongside the base spec.
