## Why

Creating a plain task named `tokentown` fails when a Hera orchestrator of the same name has branches in that repository. The task wants the branch `argus/tokentown`, but `argus/tokentown/coord-tokentown` already makes that path a ref directory, so `git worktree add` fails with `cannot lock ref`. Name-conflict suffixing only looks at worktree directories, so it never tries the next name. `fix-promoted-coordinator-namespace` fixed the opposite direction only.

## What Changes

- Worktree creation treats a candidate branch name that is already a parent of existing local branches as taken, and moves to the next numeric suffix (`tokentown-1`).
- The check covers loose and packed refs, is case-insensitive, and logs each skip. If the check itself fails, it logs and creation proceeds as before.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `worktree-management`: name-conflict suffixing also covers branch-namespace clashes.

## Impact

- `internal/agent/worktree.go` (`CreateWorktree`), shared by every task creation path. TUI, web, and macOS all get the fix from the daemon-side and shared code and already show the final task name, so no client changes are needed.
- No API or wire-contract changes. Existing branches are never renamed.
