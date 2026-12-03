# Redesign the macOS app workspace

## Why

The macOS app was not usable for daily work. `make mac-build` failed on a current toolchain (SwiftTerm's Metal shader under the default SwiftPM build system). Against a real fleet (235 tasks, 57 in progress) the sidebar was one flat, unprioritised list. Pin state cost one request per visible row. Shortcuts were hidden zero-size buttons. Most of the REST surface the TUI and web already use (usage, Hera mutations, messages, pin, discard, stop-all) was not wired.

## What changes

- Sidebar ordered by attention: Needs you, Pinned, per-project sections with in-review and done folded, Archived. State filter chips with counts. Fold state persists.
- Detail header with state and contextual Stop / Resume / Archive, a tab strip (Terminal, Changes, Files, Info, Messages) and a split view that keeps the terminal beside another tab.
- Cmd+J task switcher and Cmd+K command palette; the menu bar, palette and shortcuts help sheet are generated from the same action list (`AppState.actions`).
- Status bar: connection, fleet counts that filter the rail, pending decisions, per-account usage.
- Hera team mutations from the Teams sidebar and the Team menu: kanban, role status, nuke with preview, pin, rename, and hide/unhide (workers only for roles). A "Show hidden" toggle, and finished roles fold under a closed disclosure.
- Hera coordinator Board: read items in full, answer decisions with a frozen, retry-safe payload, mark read, defer, dismiss. A cross-team Decide sheet, a Next Decision action and a decisions count in the toolbar and status bar.
- Clean Up Merged Work sheet: compute and list safe / not-safe / unchecked candidates grouped by coordinator, and clean the `safe` scope after confirmation.
- Settings gains Projects, Backends and Accounts tabs (add, edit, delete); Backends carrying `env_vars` are locked from editing, config.toml accounts are read-only.
- Read-only Messages tab; discard a file from the Changes tab; stop all sessions; prune completed tasks.
- Terminal output stays readable while the stream connects.
- `mac-*` targets and `scripts/mac-app.sh` build with `--build-system native`; `ARGUS_MAC_SNAPSHOT` renders the window to a PNG for layout checks.
- `os.Logger` lines for async actions (success and failure).

## Non-goals (named follow-ups)

- Hera spawn, new coordinator, move, join, detach and the message inbox stay TUI-only over REST. Hide on macOS covers teams and workers only, since the daemon archives workers only.
- Cleanup cannot select individual tasks: the daemon's clean endpoint takes a scope (`safe` or `all`), not task ids, so the sheet cleans all safe candidates and never sends `all`. Per-task Removed/Kept is inferred by diffing the list.
- Resident view, posting board items, and account move.
- Sending messages or acknowledging inbox items from the Messages tab.
- Bridge and usage-routing settings controls; editing backend `env_vars` (blocked until the daemon's `PUT /api/backends/{name}` preserves them).

## Frontend parity

No daemon endpoint, event or field changes. The TUI and web SPA are unaffected.
