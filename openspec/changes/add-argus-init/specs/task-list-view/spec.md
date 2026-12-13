## MODIFIED Requirements

### Requirement: Empty-state banner

The following full-page empty-state and three-panel layout behavior SHALL apply in the default layout (`ui.tasks_rail` false). With the rail enabled, an empty rail SHALL remain visible beside a create/select hint, and the `n` action SHALL remain available.

When there are no tasks and no projects, the task page SHALL display a centered banner that says no projects exist yet and lists the bound keys for adding a project, taking the tour, and opening the command palette, using each action's currently bound key. When projects exist but there are no tasks, the banner SHALL display the hint "Press [n] to create your first task" with the currently bound key. When tasks exist, the three-panel layout SHALL be shown and no hint SHALL appear.

#### Scenario: Banner with no projects

- **WHEN** the task page is drawn with no tasks and no projects
- **THEN** the banner names the add-project, tour, and command-palette actions with their bound keys, and does not suggest creating a task

#### Scenario: Banner with projects but no tasks

- **WHEN** the task page is drawn with at least one project and no tasks
- **THEN** the create-first-task hint is rendered

#### Scenario: Layout shown with tasks present

- **WHEN** the task page is drawn and at least one task exists
- **THEN** the three-panel layout is rendered and the empty-state hint is absent

#### Scenario: Rebound key reflected

- **WHEN** `tasklist.add_project` is rebound to `A` and there are no projects
- **THEN** the banner shows `A` for adding a project
