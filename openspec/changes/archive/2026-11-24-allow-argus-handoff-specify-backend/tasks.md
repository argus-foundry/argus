## 1. MCP task creation

- [x] Add the optional backend to the `task_create` schema and pass it through the daemon to shared task creation.
- [x] Reject unknown explicit backends before worktree creation and preserve dynamic routing, account inheritance, sandbox policy, and upsert behavior.
- [x] Cover the MCP schema and passthrough, the daemon mapping, and invalid backend rejection.

## 2. Builtin handoff and verification

- [x] Document the backend directive in the builtin skill, preserve it on duplicate-name retries, and verify the embedded instructions.
- [x] Update the README reference and record the account compatibility gotcha.
- [x] Run focused tests and the repository test suite, and archive the OpenSpec change before merge.
