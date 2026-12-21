## MODIFIED Requirements

### Requirement: Archive is non-destructive

Archiving a role SHALL commit its archive state independently of Git reclaim. The archive SHALL preserve the role and its archive history. A normal archive SHALL refuse a busy session. Roles whose resources were deferred SHALL remain restorable under the existing unarchive rules.

#### Scenario: Worktree preserved

- **WHEN** a coordinator archives a role whose worktree or branch is ineligible for reclaim
- **THEN** the archive succeeds and the worktree and branch are kept

## ADDED Requirements

### Requirement: Coordinator reclaims safely landed workers

After a successful non-forced named `hera_archive`, the daemon SHALL attempt safe reclaim for the target. A non-forced call without `role_name` SHALL also revisit previously archived worker and freelance roles in the caller's orchestrator subtree. Reclaim SHALL require a current archived task and archive record in the authorized subtree, no live binding outside the archived role, no pin or resident protection, confirmed session retirement, a clean worktree, and positive merge-safety evidence for the branch tips being reclaimed. Merge inference SHALL require proof that the worker tip is included in the confirmed landed tip. Reclaim SHALL defer when a handed-off record lacks a recorded merge. The daemon SHALL use the existing guarded reclaim path for worktree and local and remote branch removal, end the archived role’s remaining binding and prune its task after Git reclaim succeeds, retain archive history, and report reclaimed and deferred candidates. Failures SHALL leave the archive committed and eligible candidates available for later sweeps. Dry runs and forced calls SHALL perform no reclaim.

#### Scenario: Archiving clean merged work reclaims its Git resources

- **WHEN** an authorized coordinator archives a worker whose branch tips are confirmed landed and whose session has retired
- **THEN** reclaim removes its worktree and local and remote branch and preserves its archive history

#### Scenario: Handed-off work is retried after merge

- **WHEN** an open PR is handed off and the daemon later records its merge
- **THEN** the initial archive keeps its Git resources and a later coordinator sweep reclaims them when eligible

#### Scenario: Reclaim fails closed

- **WHEN** a candidate has a dirty worktree, unconfirmed branch tips, an unresolved handoff, or an owner that still has a session or cannot confirm retirement
- **THEN** the call reports it as deferred and preserves its Git resources and task row

#### Scenario: Reclaim is scoped to the caller's subtree

- **WHEN** a coordinator sweeps and both a descendant and a separate orchestrator have eligible archived workers
- **THEN** the daemon may reclaim the descendant task and leaves the separate orchestrator's task untouched

#### Scenario: Read-only preview and force preserve Git resources

- **WHEN** a coordinator uses `dry_run=true` or `force=true`
- **THEN** the call performs no reclaim
