## ADDED Requirements

### Requirement: Observer-only coach

While a tutorial is active, the TUI SHALL show a coach strip with the current step's instruction and progress. The strip SHALL never take keyboard focus and SHALL never consume a key event: every key SHALL reach the same handler it would reach with no tutorial active. Tutorial controls (show hint, skip step, pause, quit) SHALL be offered as command palette rows while a tutorial is active.

#### Scenario: Keys pass through

- **WHEN** a tutorial step is active and the user presses the new-task key on the task list
- **THEN** the new-task form opens exactly as it would without the tutorial

#### Scenario: Controls in the palette

- **WHEN** the palette is opened during a tutorial
- **THEN** it lists show-hint, skip-step, pause and quit tutorial rows

### Requirement: Instructions show live key bindings

Step instructions SHALL render action references using the action's currently bound key.

#### Scenario: Rebound key in an instruction

- **WHEN** `tasklist.new` is rebound to `N` and a step's instruction references it
- **THEN** the instruction shows `N`

### Requirement: Goals advance from real state changes

Each step SHALL complete when its goal is observed from real application state: task created in the playground, task status changed, agent view entered or exited, board decision answered, task archived or pruned, coordinator created, at least a given number of worker roles bound under the tutorial coordinator, tab switched, or palette or switcher opened. A hint SHALL appear after 45 seconds without progress.

#### Scenario: First task goal

- **WHEN** the user creates a task in the playground project during the first-task step
- **THEN** the step completes and the next step's instruction appears

#### Scenario: Coordinator goal

- **WHEN** the tutorial coordinator has two worker roles bound
- **THEN** the watch-the-workers step completes

### Requirement: Lesson set

The tutorial SHALL provide, in order, the lessons Getting around, Your first task, The board, Finish and clean up, Projects and coordinators, Jumping around, and Settings and help, as described in the change proposal. A step whose prerequisite feature is not present SHALL be marked unavailable and skipped automatically.

#### Scenario: Missing feature skips cleanly

- **WHEN** settings search is not available and the Settings lesson reaches its search step
- **THEN** the step is shown as unavailable and the lesson continues

### Requirement: Playground-only jobs, tagging, and cleanup

The tutorial SHALL create tasks and coordinators only in the playground project, and starting it without a playground SHALL offer to create one. Every task the tutorial creates SHALL be tagged as a tutorial task. On finishing or quitting, the tutorial SHALL offer to delete all tagged tasks through the normal delete path.

#### Scenario: No playground

- **WHEN** the user starts the tutorial with no playground project
- **THEN** the tutorial offers to create the playground and does not start a lesson until it exists

#### Scenario: Cleanup

- **WHEN** the user accepts cleanup at the end
- **THEN** every tutorial-tagged task, worktree, and branch is removed, and no other task is touched

### Requirement: Tutorial jobs use the user's default model

Tasks and coordinators created by the tutorial SHALL run on the user's configured default backend and model, with no tutorial-specific model override and no model choice in the tutorial. Before the coordinator lesson starts any agent, the coach strip SHALL show a cost notice saying the lesson runs three agents (one coordinator and two workers) on the user's default model, and the lesson SHALL wait for the user to continue or skip.

#### Scenario: Tutorial task uses the default model

- **WHEN** the default backend is Claude with default model `opus` and a lesson creates a task
- **THEN** the task runs on Claude with model `opus`

#### Scenario: Cost notice before the coordinator lesson

- **WHEN** the user reaches the coordinator lesson
- **THEN** the coach strip shows the three-agent cost notice and no coordinator is created until the user continues

#### Scenario: Skipping the coordinator lesson

- **WHEN** the user chooses skip at the cost notice
- **THEN** no agent is started and the tutorial moves to the next lesson

### Requirement: Board lesson fallback

If the agent in the board lesson has not posted a decision within 3 minutes, the hint SHALL offer to post a sample decision. Accepting SHALL post one decision on that task's board through the daemon.

#### Scenario: Agent does not post

- **WHEN** 3 minutes pass with no decision on the lesson task's board and the user accepts the offer
- **THEN** a decision item appears on that board and the lesson can continue

### Requirement: Progress persists

Tutorial progress SHALL be stored so that restarting the TUI resumes at the same lesson and step. Starting the tutorial again after completion SHALL offer to restart from the beginning.

#### Scenario: Resume after restart

- **WHEN** the TUI restarts mid-lesson
- **THEN** the coach strip resumes at the same step
