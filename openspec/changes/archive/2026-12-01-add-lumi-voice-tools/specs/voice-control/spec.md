## ADDED Requirements

### Requirement: Session overview and activity are speakable

The system SHALL provide `task_overview` returning every live session with a one-line spoken status, a `needs_input` flag and elapsed time, accept a fuzzy spoken task name wherever a task id is accepted, and provide `task_activity` and `task_changes` returning a bounded, control-sequence-free feed of recent events and a worktree change summary.

#### Scenario: Fuzzy name resolves one task

- **WHEN** a tool is called with a spoken name that matches exactly one task
- **THEN** it acts on that task

#### Scenario: Ambiguous name is not guessed

- **WHEN** a spoken name matches several tasks equally well
- **THEN** the call fails with `ambiguous` and lists the candidates

### Requirement: Input can be sent to a live session without the master token

`task_send_input` SHALL type into a live session for a loopback caller without the API token. It SHALL refuse a session that is not live, a session blocked on a prompt, control characters, and text over 8 KiB.

#### Scenario: Not live

- **WHEN** the target has no live session
- **THEN** nothing is written and the call fails with `not_live`

#### Scenario: Non-loopback caller

- **WHEN** the request is not from a loopback host or carries a foreign Origin
- **THEN** every mutating voice tool is refused with `not_local`

### Requirement: Prompts are structured and answers are gated

The system SHALL expose a blocked session's question, plan or permission request with options, a `prompt_id`, a risk level and a reason, and SHALL accept an answer by option or text. An answer carrying a stale `prompt_id` SHALL be refused. Approving a destructive prompt SHALL be refused unless `confirmed_by_user` is true; denying SHALL NOT require it.

#### Scenario: Destructive approval

- **WHEN** a permission prompt for a deleting command is answered `approve` without confirmation
- **THEN** nothing is written and the call fails with `needs_confirm`

### Requirement: Pull requests can be read, opened and, only on confirmation, merged

`task_pr_status` SHALL report state, CI, review and mergeability. `task_pr_open` SHALL return an existing open PR instead of creating another. `task_pr_merge` SHALL refuse unless `confirm` is true and SHALL refuse a failing, pending, draft, change-requested or conflicting PR.

#### Scenario: Merge without confirm

- **WHEN** `task_pr_merge` is called without `confirm: true`
- **THEN** no merge command runs

### Requirement: Skills can be read and saved only as drafts

`skill_list` and `skill_read` SHALL be read-only. `skill_save_from_task` SHALL write only a new draft outside the knowledge base and outside live skills directories, and SHALL refuse an existing name or text that looks like a credential.

#### Scenario: Name collision

- **WHEN** the requested skill name already exists as a builtin, user or draft skill
- **THEN** nothing is written

### Requirement: Task start is spoken-friendly and duplicate-safe

`task_start` SHALL fuzzy-match the project, resolve model aliases and return the existing task with `created: false` when the name already exists in the project.

#### Scenario: Duplicate name

- **WHEN** a task with the same name exists in the project
- **THEN** no task is created and the existing task is returned
