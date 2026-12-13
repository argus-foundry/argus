## ADDED Requirements

### Requirement: Backend binary preflight before worktree creation

Fresh-task creation and existing-task start SHALL resolve the task's backend binary against the daemon process's PATH before creating a worktree or starting a session. When the binary does not resolve, creation SHALL fail with an error naming the binary, the PATH searched, and a fix, and SHALL leave no worktree, branch, or task row behind. For a custom backend, the first word of its command SHALL be resolved, and an absolute path SHALL be accepted only when it exists and is executable.

#### Scenario: Missing backend binary blocks creation cleanly

- **WHEN** a task is created for backend `codex` and `codex` does not resolve on the daemon's PATH
- **THEN** creation fails with an error naming `codex`, and no worktree, branch, or task row exists afterwards

#### Scenario: Present binary proceeds

- **WHEN** the backend binary resolves
- **THEN** creation proceeds exactly as before
