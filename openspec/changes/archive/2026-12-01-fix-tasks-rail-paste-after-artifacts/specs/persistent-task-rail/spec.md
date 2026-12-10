## ADDED Requirements

### Requirement: Restore Tasks rail input after closing artifacts

Closing the artifact browser SHALL restore input to the Tasks rail region from which it was opened, provided that region is still available.

#### Scenario: Paste a URL after closing the artifact browser

- **GIVEN** a live task terminal has focus in the Tasks rail
- **WHEN** the user opens and closes the artifact browser and pastes a URL
- **THEN** the same session SHALL receive the complete URL in a single bracketed-paste write

#### Scenario: Return to task navigation after closing the artifact browser

- **GIVEN** the task list has focus in the Tasks rail
- **WHEN** the user opens and closes the artifact browser
- **THEN** task navigation and filter input SHALL return to the task list
