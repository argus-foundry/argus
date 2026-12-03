# TUI agent checklist

## Purpose

Display an agent's progress and relevant board blocker in the local TUI.

## Requirements

### Requirement: Opt-in live agent checklist

The local TUI SHALL ship with the agent checklist off and expose a persisted Agent checklist toggle in Settings. Changes SHALL take effect without a restart.

#### Scenario: A user enables the checklist

- **WHEN** a user enables Agent checklist in Settings
- **THEN** the local TUI reads the active task plan and retains the enabled setting across restarts

### Requirement: Checklist follows the active agent plan

The local TUI SHALL follow the active Claude Code or Codex task's recorded plan, mapping steps to done, current, and pending. The checklist SHALL disappear when the active task has no plan.

#### Scenario: A plan changes while the task is visible

- **WHEN** the active agent updates or clears its plan
- **THEN** the panel reflects the new plan or disappears when the plan is empty

### Requirement: Checklist presentation and interaction

The open task rail SHALL show the checklist between Git and the board in expanded view and above the board in focus view. It SHALL show the current position, completion meter, folded done steps, current step elapsed time and pending steps. Long step names SHALL truncate with an ellipsis. With the rail closed, the current step SHALL appear in a non-interactive status chip.

#### Scenario: Toggle completed rows

- **WHEN** the checklist has focus and the operator presses Enter
- **THEN** the completed rows unfold or fold and the choice is remembered for that task

#### Scenario: Current step is waiting on a board item

- **WHEN** a step is in progress and the task has an open undeferred decision or blocking action
- **THEN** the checklist shows a waiting line identifying that board item

#### Scenario: Checklist animation stops

- **WHEN** the checklist is hidden or the TUI loses terminal focus
- **THEN** checklist animation stops and emits no checklist cell redraws
