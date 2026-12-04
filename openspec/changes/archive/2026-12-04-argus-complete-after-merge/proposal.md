# Add an after-merge mode to argus-complete

## Why

Users often ask a session to complete its Argus task while its PR is still waiting to merge. Pi already forwards the trailing words in `/skill:argus-complete after merged`, but the builtin skill only describes immediate completion.

## What Changes

- Teach the shared builtin skill to recognize an explicit after-merge request, pin the task's GitHub PR, and wait for confirmed merge before calling the existing completion tool.
- Keep a plain invocation immediate for tasks without a PR or when the user explicitly wants to complete now.
- Resolve the current worktree at runtime rather than depending on Claude-specific inline shell expansion.

## Non-goals

- No merging, enabling auto-merge, stopping or archiving sessions, or changing Hera role status.
- No durable watcher that survives session exit or the wait deadline. Durable per-task merge triggers are a separate follow-up.
- No REST, TUI, web/PWA, or macOS behavior changes. This is shared agent skill guidance, not a frontend-specific control.
