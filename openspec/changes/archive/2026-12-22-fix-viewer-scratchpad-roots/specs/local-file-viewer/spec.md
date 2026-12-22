## MODIFIED Requirements

### Requirement: File access remains inside agent folders

Argus SHALL accept absolute and home-relative paths. It SHALL constrain reads to existing worktrees from any task, including archived tasks, task-scoped Claude scratch directories, Claude session scratchpads, known task-scoped Codex output directories, and Argus artifact storage. Argus SHALL resolve symlinks, refuse traversal or symlink escapes, and read only regular files. Argus SHALL refuse secret basenames and path segments, including when reached through a symlink.

A Claude session scratchpad SHALL be exactly `<temp>/claude-<uid>/s/<digits>/scratchpad`, under a trusted temporary base and the daemon user's uid. Its session id maps to no task, so it is not task-scoped: any scratchpad of this user is readable. No other path under `claude-<uid>/s` SHALL be allowed by this rule.

#### Scenario: View a file from an archived task

- **WHEN** the archived task's worktree still exists and contains a shareable file
- **THEN** the viewer can read the file

#### Scenario: Refuse an out-of-scope or secret file

- **WHEN** the requested path escapes an agent folder or matches a secret name
- **THEN** Argus returns 403 with the applicable reason

#### Scenario: Report an absent file

- **WHEN** a file inside an allowed folder has been removed
- **THEN** Argus returns 404 with a JSON reason

#### Scenario: View a file from a session scratchpad

- **WHEN** the requested file is inside this user's session scratchpad
- **THEN** the viewer can read the file

#### Scenario: Refuse a path beside a session scratchpad

- **WHEN** the requested path is another sibling under `claude-<uid>`, or a link leaving the scratchpad
- **THEN** Argus returns 403
