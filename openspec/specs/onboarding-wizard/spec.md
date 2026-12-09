# onboarding-wizard Specification

## Purpose
A guided setup wizard (`argus init`): a step engine with per-step key bindings, a full-screen renderer in the Argus theme, and the Welcome, Prerequisites and Finish steps.
## Requirements
### Requirement: Step engine with per-step key bindings

The system SHALL implement the setup wizard as an ordered list of steps run by a shared engine against a small UI interface. Each step SHALL declare the key bindings of every screen it shows. A step SHALL be able to finish by moving to the next step, back to the previous step, or quitting. The engine SHALL log `[onboarding] step <id> <outcome>` for every step it leaves.

#### Scenario: Steps run in order

- **WHEN** the wizard runs and the user accepts every screen
- **THEN** the steps `welcome`, `prereqs` and `finish` are shown in that order, and the run is reported as completed

#### Scenario: Back moves to the previous step

- **WHEN** the user goes back from `prereqs`
- **THEN** the `welcome` step is shown again

#### Scenario: Later steps need no engine change

- **WHEN** a step is added to the list before `finish`
- **THEN** it runs between `prereqs` and `finish` with no change to the engine

### Requirement: Key legend on every screen

Every wizard screen SHALL show a one-line key legend listing that screen's own bindings, for example `enter next · esc back · r re-check · q quit`. The legend SHALL be generated from the same binding list the screen dispatches keys from, so a screen never shows a key it ignores or omits one it handles. When a page's content does not fit, the legend SHALL include a scroll binding and the scroll keys SHALL work.

#### Scenario: Legend matches handled keys

- **WHEN** the legend test renders every screen
- **THEN** each legend key is handled by that screen, and each handled key appears in the legend

#### Scenario: Welcome legend

- **WHEN** the welcome screen is shown
- **THEN** its legend is `enter next · q quit`

### Requirement: Welcome step

The `welcome` step SHALL say in about three lines what setup does: it checks this Mac, shows the exact fix for anything missing, can be quit and resumed, and changes nothing on the machine except recording that setup finished.

#### Scenario: Welcome offers next and quit

- **WHEN** the wizard opens
- **THEN** the welcome screen is shown with `enter next` and `q quit`

### Requirement: Prerequisites step

The `prereqs` step SHALL run the prerequisite checks from `internal/prereq` and show each result as pass, warning or failure with its fix text. `r` SHALL run the checks again. While any check fails, the step SHALL NOT offer Next. The user SHALL be able to quit at any time and run the wizard again later.

#### Scenario: Failure blocks Next

- **WHEN** a required check fails
- **THEN** the failing check and its fix are shown, `enter next` is not in the legend, and pressing Enter does nothing

#### Scenario: Re-check clears a fixed failure

- **WHEN** the failure has been fixed and the user presses `r`
- **THEN** the checks run again and, when none fails, `enter next` is offered

#### Scenario: Warnings do not block

- **WHEN** only warnings are present
- **THEN** Next is offered and the warnings are listed with their fixes

### Requirement: Finish step and completed-version state

The `finish` step SHALL summarize any remaining warnings with their fixes and say the next command to run (`argus`). Pressing Enter on it SHALL write the config key `onboarding.completed_version` and nothing else. Quitting at any step before that SHALL write nothing, and SHALL NOT create the database.

#### Scenario: Finish records the version

- **WHEN** the user presses Enter on the finish screen
- **THEN** `onboarding.completed_version` holds the wizard version and no other key is written

#### Scenario: Quitting writes nothing

- **WHEN** the user quits from any step before finish
- **THEN** no state is written and the run is reported as not completed

### Requirement: argus init command

`argus init` SHALL open the full-screen wizard, drawn with the Argus theme colors, and SHALL require an interactive terminal. `argus init --check` SHALL run only the prerequisite checks non-interactively, print the same checks and fixes that `argus doctor --prereqs` prints, and exit 1 when a required check fails.

#### Scenario: Non-interactive check fails

- **WHEN** `argus init --check` runs on a machine where the default backend's CLI is not found
- **THEN** no prompt is shown, the failing check and its fix are printed, and the exit code is 1

#### Scenario: No terminal

- **WHEN** `argus init` runs without an interactive terminal
- **THEN** it prints that a terminal is needed, suggests `argus init --check`, and exits 2

