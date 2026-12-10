## 1. Restore focus and verify paste

- [x] 1.1 Restore the Tasks rail page's tview focus on artifact browser close, honoring the originating input region.
- [x] 1.2 Add an event-loop regression that enters a Tasks rail terminal, opens and dismisses its artifact browser, and verifies the same live session receives the complete pasted URL in one write. Verify navigation and filter paste after closing a browser opened from the rail.
- [x] 1.3 Document the tview focus invariant and verify the TUI regression.
- [x] 1.4 Verify the mode transition is race-free with the PTY size loop after rebasing onto the visibility synchronization in #1295.
