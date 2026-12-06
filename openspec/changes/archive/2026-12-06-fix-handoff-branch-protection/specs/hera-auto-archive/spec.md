## ADDED Requirements

### Requirement: A handed-off branch outlives cleanup until its PR merges

When the latest archive record of a task is `handed_off` and its PR is not recorded as merged, no Argus cleanup path SHALL delete that branch on the remote: nuke, clear archive, task delete, bulk delete, prune, the reclaim and orphan sweeps, and stacked-branch cleanup. Argus SHALL NOT close the PR. If the records cannot be read, the branch SHALL be kept. Local worktree and local branch cleanup are unaffected. While such a record is unsettled, reclaim and prune SHALL keep the task row.

#### Scenario: Nuke after a handed-off archive

- **WHEN** a handed-off archived role is nuked and reclaimed
- **THEN** the worktree is removed, the remote branch still exists, and the task row remains until the PR settles

#### Scenario: Closed without merge keeps the branch

- **WHEN** the record was settled as closed without a merge and the task is later cleaned up
- **THEN** the remote branch still exists

#### Scenario: Merged work is cleaned normally

- **WHEN** the record was settled as merged
- **THEN** cleanup is no longer blocked by it

### Requirement: Handoff watching does not depend on the task row

The PR poller SHALL watch an unsettled `handed_off` record even when its task row has been deleted, using the recorded branch and PR URL. A PR closed without a merge SHALL post the coordinator `decision` item even when the role was nuked and cannot be revived. A terminal PR result whose settlement failed SHALL be polled again.

#### Scenario: Nuked role's PR closes

- **WHEN** the PR of a nuked, handed-off role closes unmerged
- **THEN** the coordinator board gets a `decision` item and the record is settled

#### Scenario: Task row deleted

- **WHEN** the task of an unsettled handoff has been deleted and its PR closes unmerged
- **THEN** the coordinator board gets a `decision` item
