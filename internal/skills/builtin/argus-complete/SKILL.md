---
name: argus-complete
description: Mark the current Argus task as complete now or after its pull request merges. Use when the user wants to complete the current worktree's task or says to complete it after merge.
allowed-tools: mcp__argus__task_complete
---

# Mark Current Task Complete

Mark the Argus task owning the current worktree as `complete`. This sets the task's status to `complete` and stamps `EndedAt`. It does **not** stop a running agent session — if an agent is still attached, the user should stop it separately first.

This skill is **not** the same as `/argus-archive`. `/argus-archive` moves the task into the Archive section (a visibility flag, independent of status). `/argus-complete` transitions the workflow status to `complete`. Use `/argus-complete` when the work is finished; use `/argus-archive` (separately, optionally) if you also want it removed from the active task list.

## Choose when to complete

1. Run `pwd` from the task workspace and save the absolute path as `cwd`. Keep that path for the final tool call.
2. A bare invocation or a request to complete now goes straight to **Complete the task**, without looking up a PR. If the user asks to complete after merge (e.g. `/skill:argus-complete after merged` in Pi), follow **Wait for merge** first.

## Wait for merge

1. If the user supplies the task's PR URL or this session already established it, resolve its canonical URL with `gh pr view "$PR_URL" --json url`. Otherwise, from the task worktree, get `BRANCH` from `git branch --show-current` and resolve `REPO` (`HOST/OWNER/REPO`) from `git remote get-url origin`. Do not rely on GitHub CLI's default repository. Only with a nonempty branch and a known same-repository target, run `gh pr list --repo "$REPO" --state all --head "$BRANCH" --limit 2 --json url,headRefOid,isCrossRepository`. Accept exactly one result, only if it is not cross-repository and its head commit matches `git rev-parse HEAD`. If lookup fails or the task's PR is missing or unclear, report why, suggest providing its exact URL, and leave the task unchanged.
2. Pin the canonical `url` returned by GitHub. Tell the user which PR you are checking and that the wait lasts up to 30 minutes in this session. Pass the following block to `bash -s -- "$PR_URL"` via a quoted heredoc, with `PR_URL` set to the pinned URL. Set the tool deadline to at most 1800 seconds; never restart the wait if the tool times out. The first check is immediate.

```bash
pr_url=$1
SECONDS=0
while (( SECONDS < 1800 )); do
  state=$(gh pr view "$pr_url" --json state --jq .state) || {
    echo 'Could not read PR state.' >&2
    exit 1
  }
  (( SECONDS < 1800 )) || break
  case "$state" in
    MERGED) printf 'MERGED\n'; exit 0 ;;
    CLOSED) echo 'PR closed without merging.' >&2; exit 1 ;;
    OPEN) ;;
    *) echo 'Unexpected PR state.' >&2; exit 1 ;;
  esac
  remaining=$((1800 - SECONDS))
  (( remaining > 30 )) || break
  sleep 30 || exit 1
done
echo 'PR still not confirmed merged within the wait window.' >&2
exit 1
```

3. Go to **Complete the task** only if the command succeeds and prints `MERGED`. On any other result, timeout, or cancellation, leave the task unchanged and report why if the session is still active. Do not merge, enable auto-merge, set up a background job, stop the session, or archive the task.

## Complete the task

Call `mcp__argus__task_complete` with the saved `cwd` only; do not pass `id`. Argus resolves the task from the worktree path. Report the tool's response verbatim in one line. If it errors or says the task is already complete, surface that response and stop; do not retry with guessed arguments.
