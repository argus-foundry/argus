## Why

The web file viewer refused files in Claude Code's session scratchpad (`<temp>/claude-<uid>/s/<digits>/scratchpad`) as outside the agent's folders. That path carries no worktree slug, and it is the main place agents put files to share.

## What Changes

- Allow that exact shape under the trusted temporary bases. Symlink and secret rules are unchanged.
- Trade-off: the id maps to no task, so any of this user's session scratchpads is readable.

## Non-Goals

- A Codex scratch layout: none is established; follow-up if one is.
