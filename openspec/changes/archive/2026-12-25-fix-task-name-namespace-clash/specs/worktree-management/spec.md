## MODIFIED Requirements

### Requirement: Name-conflict suffixing

When the deterministic worktree path already exists for a different worktree, or the candidate branch name is already the parent of existing local branches (for example `argus/foo` when `argus/foo/coord-foo` exists), the system SHALL append a numeric suffix (`-1`, `-2`, …) to the task name and branch until a free slot is found, returning the suffixed final name. The branch check SHALL include packed as well as loose local heads, SHALL ignore case, and SHALL leave existing branches unchanged. If the branch check itself fails, the system SHALL log the failure and proceed with ordinary creation. If no free slot is found after exhausting the suffix range, it SHALL return an error.

#### Scenario: Duplicate name gets a numeric suffix

- **WHEN** a worktree is created for "fix-bug" when a worktree at that path already exists
- **THEN** the returned final name is "fix-bug-1" and the branch is `argus/fix-bug-1`

#### Scenario: Name matches a Hera orchestrator's branch namespace

- **WHEN** a plain task named "tokentown" is created in a repository that has the branch `argus/tokentown/coord-tokentown`
- **THEN** the returned final name is "tokentown-1", the branch is `argus/tokentown-1`, and `argus/tokentown/coord-tokentown` is unchanged

#### Scenario: Suffixed name is also a branch namespace

- **WHEN** a task named "foo" is created and branches exist under both `argus/foo/` and `argus/foo-1/`
- **THEN** the returned final name is "foo-2"

#### Scenario: Similar branch name is not a clash

- **WHEN** a task named "foo" is created and the only similar branch is `argus/foo-bar/baz`
- **THEN** the returned final name is "foo" with no suffix
