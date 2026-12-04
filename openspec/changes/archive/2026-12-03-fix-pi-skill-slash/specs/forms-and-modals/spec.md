## MODIFIED Requirements

### Requirement: Skill autocomplete in the prompt

The new-task form SHALL offer skill autocomplete when the space-delimited token at the cursor begins with the backend-specific skill prefix, using "$" for Codex, "/skill:" for Pi, and "/" for all others. Accepting a suggestion SHALL replace the triggering token with the prefix plus the skill name and a trailing space; pressing Tab in the prompt while the dropdown is open SHALL accept the suggestion without advancing focus.

#### Scenario: Backend skill prefix opens autocomplete

- **WHEN** the prompt cursor sits within a token starting with the backend's skill prefix that matches at least one skill
- **THEN** the autocomplete dropdown opens with the matching skills

#### Scenario: Accept replaces the token

- **WHEN** the user accepts a skill suggestion
- **THEN** the triggering token is replaced with the backend’s skill prefix, the skill name, and a trailing space

#### Scenario: Tab accepts without advancing focus

- **WHEN** the prompt field is focused, the skill dropdown is open, and the user presses Tab
- **THEN** the suggestion is accepted and focus stays on the prompt field
