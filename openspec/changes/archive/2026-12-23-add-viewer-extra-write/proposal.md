# Open configured write folders in the local file viewer

## Why

Agents write to folders outside their worktree that are listed in `[sandbox] extra_write`, such as `~/.sketch`. The viewer in Decide and the Argus web app refuses those files with "outside the agent's folders".

## What changes

- The viewer also reads the live global and per-project `extra_write` entries. It does not take the sandbox's temp roots.
- Entries broad enough to expose home, credentials stores or whole temp trees are skipped and logged.
- `deny_read` (built-in, global and every project) is refused everywhere in the viewer.
- The secret-file filter also matches backups and variants of the listed secret names.

## Non-Goals

- TUI: has no file viewer. No change.
- macOS app: does not call `/api/local-files`. No change; a macOS file viewer remains a follow-up.
- The optional loopback Theia workspace uses `file://` links, not this API. No change.
- Linking paths inside inline code spans on Decide is owned by Takk (follow-up).
