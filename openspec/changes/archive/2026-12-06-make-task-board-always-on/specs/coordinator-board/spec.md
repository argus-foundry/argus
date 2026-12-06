## ADDED Requirements

### Requirement: Task board owners remain ordinary tasks

A task whose only live Hera binding belongs to its own solo task board SHALL NOT count as Hera-managed. It SHALL remain in the Tasks list whether or not hide-Hera-managed is on, SHALL appear in the jump switcher's Tasks column, and SHALL keep its project grouping. Promotion to a team coordinator, or joining a team as a worker, SHALL follow the existing managed-task rules.

#### Scenario: First board post on a plain task

- **WHEN** an ordinary task posts its first board item while hide-Hera-managed is on
- **THEN** the task stays in the Tasks list in the same project group, and its board shows the new item

#### Scenario: Jump switcher

- **WHEN** the jump switcher opens after a plain task has created its board
- **THEN** the task appears in the Tasks column

#### Scenario: Promoted owner

- **WHEN** a task with a solo board is promoted to coordinate a team
- **THEN** the existing Hera-managed rules apply to it
