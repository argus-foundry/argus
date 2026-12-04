## 1. Workspace filter

- [x] Add focused filter input and paste routing; show the query, matching paths, and a no-match state.
- [x] Resolve collapsed directory contents off-thread; reject stale results and preserve normal browsing and artifact behavior.
- [x] Register `filepanel.filter` in the keymap/help, update the README Workspace shortcut table, and document focus/paste and async invariants.

## 2. Verification

- [x] Test matching, keyboard and paste routing, confirm/clear, selection safety, collapsed directories, refresh/task-switch behavior, and artifact isolation.
- [x] Run the affected Go tests and run `make pre-pr` before opening or updating a PR.
- [x] Archive the OpenSpec change in the same PR.
