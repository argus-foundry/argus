## Why

On 2026-11-22 two handed-off roles (open, green PRs) were nuked after archive. Nuke cleanup ran `git push origin --delete`, which made GitHub close both PRs, then pruned the task rows. The PR poller iterates task rows, so the open handoff records were never settled and no decision item was posted.

## What Changes

- No Argus cleanup path (nuke, clear archive, task delete, bulk delete, prune, reclaim and orphan sweeps, stacked-branch cleanup) deletes the remote branch of a handed-off archive that has not merged.
- A task row with an unsettled handoff is not pruned by reclaim or prune.
- The PR poller keeps watching an unsettled handoff whose task row is gone, falls back to the recorded PR URL, and retries a terminal result that failed to settle.
- The archive record stores the task's branch.

## Impact

Nuking a handed-off role still removes the worktree and local branch. The remote branch stays; GitHub's own merge settings decide its fate. Records whose task was pruned before this change have no stored branch and are not revisited. No REST, web or macOS surface changes.
