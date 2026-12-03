## MODIFIED Requirements

### Requirement: Archive is race-safe and atomic

`hera_archive` SHALL perform Argus-side re-verification and writes in one local database transaction after fencing the affected hosted boards and validating their blockers: the task is still in a status allowed for its archive kind; the role and task are not pinned, resident or standing-team; the role is not `blocked`; no other live role is bound to the task (a sub-coordinator's own coordinator hat excepted); no hera mail sent by the role to a live recipient is unread; no live plan-DAG dependent; every child role archived. A hosted board fence SHALL remain in effect through commit and protect the check for open `decision`, `action`, `todo` or `task` items. In that same transaction it SHALL mark the role's unread mail read and forward its digest to the coordinator, mark stale daemon merge notices read, enqueue an idempotent intent to re-post and resolve the sub-coordinator's open `fyi` items, end the child coordinator binding(s), archive the child orchestrator(s) (both `hera_orch_links` children and plan-DAG `kind=subcoord` children), archive the task, hide the role, and write the archive record. Git safety (merged or handed-off) SHALL be checked before the transaction and re-checked immediately before it opens (a git subprocess must not run under the database lock), and session idleness SHALL be re-checked as the last step before commit. If a check or local write fails before commit, the local transaction SHALL roll back, the fence SHALL be released without item changes, and the tool SHALL report refusal. After local commit, the service SHALL atomically re-post and resolve the items under the recorded operation ID. The tool SHALL report pending reconciliation while confirmation is unavailable, and SHALL report completed forwarding only after the service confirms it. Events SHALL be emitted only after the corresponding state commits.

#### Scenario: State changing after the predicate stops the archive

- **WHEN** a new live binding, unread outbox mail, a reopened status, a live dependent, a live child role, or an open decision/action/todo/task item appears after the predicate passed
- **THEN** the transaction rolls back and nothing is archived

#### Scenario: Any failing write step rolls everything back

- **WHEN** the mail forward, the FYI intent write, the child coordinator binding end, the child orchestrator archive, the task archive, the role hide, or the record write fails
- **THEN** none of the other writes persist (including the mail still being unread) and the role is reported refused

#### Scenario: Sub-coordinator archive archives its child orchestrator

- **WHEN** a done-done sub-coordinator is archived
- **THEN** its child orchestrator is archived, its child coordinator binding is ended, and its open FYI items are forwarded exactly once to the parent board by the durable operation

#### Scenario: Stale merge prompts do not block archive

- **WHEN** a complete role has only unread daemon merge prompts identified by durable provenance
- **THEN** dry run reports archivable without writing and archive marks the prompts read atomically with hiding the role

#### Scenario: Notice retirement rolls back

- **WHEN** any later archive check or write fails after stale prompts were marked read
- **THEN** the prompts remain unread and all archive writes roll back

### Requirement: Handed-off archives are watched until the PR settles

The daemon PR poller SHALL treat an archived task with an unsettled `handed_off` record as poll-eligible. When its PR merges, the system SHALL settle the record, advance a still-`in_review` task to `complete`, and durably enqueue the corresponding hosted `fyi` item on the coordinator's board. When its PR closes WITHOUT merging, the system SHALL, in one transaction, settle the record as closed-unmerged, un-archive the task, un-hide the role, roll the task to `in_progress` through the exact-status-gated revive, and durably enqueue a `decision` board item on the coordinator's board naming the role and PR. A revive failure SHALL NOT suppress the board intent. Both outcomes SHALL use stable operation IDs and reconcile publication after service outages. An open PR SHALL change nothing. Merge notices for archived roles SHALL NOT be sent through the role-mail channel. A coordinator-only `hera_unarchive(cwd, role_name, [orchestrator])` tool SHALL un-archive and revive a role the same way (record settled as handed back) without git checks.

#### Scenario: Merge settles the record

- **WHEN** the PR of a handed-off archived role merges
- **THEN** the record is settled, an `in_review` task becomes `complete`, and the coordinator board gets a `fyi` item

#### Scenario: Close without merge revives the role

- **WHEN** the PR of a handed-off archived role closes unmerged
- **THEN** the task is un-archived, the role is back on the rail in `in_progress`, and the coordinator board has an open `decision` item

#### Scenario: Revive failure still reaches the coordinator

- **WHEN** the revive step fails after a closed-unmerged PR
- **THEN** the board item is still posted and the failure is logged

#### Scenario: Settled and forced records are not polled

- **WHEN** a record is settled, or has kind `merged` or `forced`
- **THEN** the archived task is not poll-eligible

#### Scenario: Coordinator hands a role back

- **WHEN** a coordinator calls `hera_unarchive` for a handed-off archived role
- **THEN** the role is un-archived and revived and the record is settled as handed back
