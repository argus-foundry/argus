## 1. Implementation

- [x] Add Directory to `internal/tui/modal/copychoice.go` and wire it to the existing clipboard helper in `internal/tui/app.go`, including success logging without dumping the clipboard value.
- [x] Update the task-list action label (help and command palette), README reference, and task-list gotchas. Keep the binding unchanged.

## 2. Verification

- [x] Test the menu's ordering and conditional choices and verify confirmation writes the exact task path using the clipboard test seam.
- [x] Verify the missing-path and cancel behavior without touching the system clipboard, and run the focused TUI tests.
- [x] Merge the delta into the base spec, update the task-list spec's cross-reference, and archive this change before merge.
