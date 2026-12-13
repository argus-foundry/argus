# tui-tutorial Specification

## Purpose
Teach the real TUI with a docked, observer-only coach panel that watches real events and walks the user through lessons without taking focus or consuming a key.
## Requirements
### Requirement: Observer-only docked coach

While a tutorial is running and not hidden, the TUI SHALL show a coach panel of about 10 rows docked at the bottom of the screen, above the status bar, with the rest of the TUI shrinking to fit. The panel SHALL never take keyboard focus, SHALL never consume a key event, and SHALL not move focus when clicked: every key SHALL reach the same handler it would reach with no tutorial. The panel SHALL show the lesson title, step N of M, the current instruction with the real keys highlighted, a one-line key legend for the coach itself, and a brief confirmation when a step completes.

#### Scenario: Keys pass through

- **WHEN** a tutorial step is showing and the user presses the Projects tab key
- **THEN** the Projects tab opens exactly as it would without the tutorial, and the step advances

#### Scenario: Docked layout

- **WHEN** the tutorial starts
- **THEN** the coach occupies about 10 rows directly above the status bar and the page above it shrinks by the same amount

#### Scenario: Click does not steal focus

- **WHEN** the user clicks inside the coach panel
- **THEN** keyboard focus stays on the real UI and subsequent keys still reach it

### Requirement: Hide and show the coach

A rebindable global action `global.coach`, default `ctrl+t`, SHALL hide or show the coach while a tutorial is running. It SHALL NOT fire while a text field or live pane holds the keyboard or outside the plain task-list mode, and SHALL pass through untouched when no tutorial is running. A hidden coach SHALL keep observing events so progress continues.

#### Scenario: Hide and show

- **WHEN** a tutorial is running and the user presses the coach key twice
- **THEN** the coach disappears and the page regains its rows, then the coach returns

#### Scenario: No tutorial running

- **WHEN** no tutorial is running and the user presses the coach key
- **THEN** nothing changes

#### Scenario: Listed in help

- **WHEN** the help overlay is opened
- **THEN** it lists the coach key, generated from the keymap

### Requirement: Instructions show live key bindings

Step instructions SHALL render action references using the action's currently bound key.

#### Scenario: Rebound key in an instruction

- **WHEN** `global.palette` is rebound to another key and a step's instruction references it
- **THEN** the instruction shows the new key

### Requirement: Goals advance from observed events

Each step SHALL complete when its goal is observed from real application events: a tab switched to a named tab, the help overlay opened or closed, the command palette opened or closed. A hint SHALL appear after 45 seconds without progress. A step SHALL be skippable. The closing step has no goal.

#### Scenario: Tab goal

- **WHEN** the user switches to the Projects tab during the first step
- **THEN** the step completes and the next step's instruction appears

#### Scenario: Hint after a stall

- **WHEN** 45 seconds pass on a step without progress
- **THEN** the step's hint appears in the coach

### Requirement: Lesson 1, Getting around

The tutorial SHALL provide the lesson "Getting around" with steps: switch to the Projects tab, switch back to Tasks, open help, close help, open the command palette, close the command palette, then a closing step stating the lesson is done and what comes next.

#### Scenario: Full walk

- **WHEN** the user performs each action in order
- **THEN** the coach reaches the closing step and the lesson is marked complete

### Requirement: Entry and controls through the palette

The command palette SHALL offer "Start tutorial" (or "Restart tutorial" after completion). While a tutorial is running it SHALL also offer Hide or Show tutorial coach, Skip tutorial step and Quit tutorial. Starting after a quit SHALL resume at the saved step.

#### Scenario: Skip

- **WHEN** the user picks Skip tutorial step
- **THEN** the current step is skipped and the next step shows

#### Scenario: Quit and resume

- **WHEN** the user quits the tutorial and later starts it again
- **THEN** it resumes at the step where it stopped

### Requirement: Progress persists

Tutorial progress (lesson, step, completed, running, hidden) SHALL be stored so that restarting the TUI resumes a running tutorial at the same step with the same hidden state.

#### Scenario: Resume after restart

- **WHEN** the TUI restarts mid-lesson
- **THEN** the coach resumes at the same step

