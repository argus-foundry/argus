## MODIFIED Requirements

### Requirement: Copy-choice modal

The copy-choice modal SHALL present a list of clipboard targets for the selected task and report the user's selection. It SHALL always offer **Name** and **ID**, offer **Prompt** only when the task's prompt is non-empty, and offer **Directory** only when the task has a non-empty recorded worktree path. The choices SHALL be ordered Name, Prompt (when offered), ID, Directory (when offered), with Name initially highlighted. Up/Down (and `j`/`k`) SHALL move the selection cursor among the available choices; Enter SHALL confirm the highlighted choice; Esc or Ctrl+Q SHALL cancel without selecting. The modal SHALL expose its outcome (selected target, or canceled) for the caller to act on.

#### Scenario: Prompt choice hidden when prompt is empty

- **WHEN** the modal is built for a task whose prompt is empty
- **THEN** the modal omits Prompt and highlights Name

#### Scenario: Directory choice hidden when the worktree path is missing

- **WHEN** the modal is built for a task with no recorded worktree path
- **THEN** the modal omits Directory even if the task's project has a configured repository path

#### Scenario: Selecting a choice reports it

- **WHEN** the user highlights the Prompt choice and presses Enter
- **THEN** the modal reports the Prompt choice as selected and not canceled

#### Scenario: Selecting the ID choice reports it

- **WHEN** the user highlights the ID choice and presses Enter
- **THEN** the modal reports the ID choice as selected and not canceled

#### Scenario: Selecting Directory copies the recorded worktree path

- **WHEN** the task has a recorded worktree path and the user confirms Directory
- **THEN** the modal reports Directory as selected, the caller dismisses the modal, and the clipboard receives the recorded path verbatim, without substituting a project path or checking whether the directory exists on the TUI host

#### Scenario: Highlighted choice remains visible when the dialog is short

- **WHEN** the dialog has room for at least one choice but not the entire list
- **THEN** the visible rows include the highlighted choice as the user navigates

#### Scenario: Cancel reports no selection

- **WHEN** the user presses Esc or Ctrl+Q
- **THEN** the modal reports canceled and no choice selected
