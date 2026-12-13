## ADDED Requirements

### Requirement: Task-list add-project and tour actions

The keymap SHALL define two rebindable task-list actions: `tasklist.add_project`, bound to `p` by default, which opens the project add dialog (scan a directory or add manually) without leaving the Tasks tab; and `tasklist.tour`, bound to `t` by default, which starts the interactive tutorial, or the setup flow when no tutorial is available. Both SHALL appear in the generated help overlay and the command palette.

#### Scenario: Add a project from the task list

- **WHEN** the task list has focus and the user presses `p`
- **THEN** the project add dialog opens and the active tab stays Tasks

#### Scenario: Help lists the actions

- **WHEN** the help overlay is opened from the task list
- **THEN** it lists add-project and tour with their bound keys
