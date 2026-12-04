## ADDED Requirements

### Requirement: Builtin argus-complete supports completion after a PR merge

The builtin `argus-complete` skill SHALL document immediate completion for an unqualified invocation and merge-gated completion when the user explicitly asks for it, including Pi's `/skill:argus-complete after merged`. It SHALL instruct the agent to use the current task worktree path as `cwd` for the existing completion tool without depending on harness-specific shell expansion.

For merge-gated completion, the skill SHALL instruct the agent to resolve and pin the task's PR by canonical URL before waiting, report which PR it is watching, and poll its GitHub state no more often than every 30 seconds for at most 30 minutes while the session is active. Only a successful check reporting `MERGED` permits a call to complete the task. The skill SHALL NOT instruct the agent to merge the PR, enable auto-merge, archive or stop the session, or set up a background job.

#### Scenario: Task PR is already merged

- **WHEN** the user requests after-merge completion and the task's PR is confirmed merged on the first check
- **THEN** the skill directs the agent to complete the current task without waiting

#### Scenario: Open PR merges during the wait

- **WHEN** the task's PR is initially open and later reports `MERGED` during the wait
- **THEN** the skill directs the agent to complete the task only after seeing that result for the pinned PR

#### Scenario: Merge cannot be confirmed

- **WHEN** no unambiguous PR can be resolved, GitHub lookup fails, the PR closes unmerged, or the wait ends without confirmed merge
- **THEN** the skill directs the agent to stop without changing the task and report why if the session is still active

#### Scenario: Plain invocation remains immediate

- **WHEN** the user invokes the skill without a merge condition
- **THEN** the skill directs the agent to call the completion tool without a PR lookup
