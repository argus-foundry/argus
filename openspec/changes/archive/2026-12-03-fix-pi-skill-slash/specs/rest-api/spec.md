## MODIFIED Requirements

### Requirement: Backend listing carries family metadata

`GET /api/backends` SHALL include, per configured backend, its family `kind` (`claude`, `codex`, `pi`, `opencode`, `antigravity`, or empty for custom), a `label` (the family's human label when the backend is named after its family, otherwise the backend's own name so two instances of one family stay distinguishable), the prompt `skill_prefix` (`$` for Codex, `/skill:` for Pi, `/` otherwise), `session_switcher` (whether the Claude session endpoints accept it), and `account_move` `{supported, preserves_conversation}` (true only for families with a tested conversation transfer: Claude and Codex). The create and update responses SHALL carry the same fields for the stored backend. The listing SHALL also include the reserved `dynamic` selector with `name` and `kind` equal to `dynamic`, `label` equal to `Dynamic`, and no command metadata. The `dynamic` selector SHALL NOT be creatable, updatable, or deletable as a command backend. Clients SHALL use these fields instead of hardcoding backend names.

#### Scenario: Backend list includes dynamic selector

- **WHEN** a client requests the backend list
- **THEN** the response includes the reserved dynamic selector without command metadata

#### Scenario: Second instance keeps its own label
- **WHEN** a backend named `claude-haiku` runs the `claude` command
- **THEN** its kind is `claude` and its label is `claude-haiku`

#### Scenario: Antigravity listed with metadata
- **WHEN** the backend roster contains `antigravity` with command `agy`
- **THEN** its entry has kind `antigravity`, label `Antigravity`, skill_prefix `/`, and session_switcher false

#### Scenario: Pi prefix follows the backend family

- **WHEN** the roster contains a custom-named backend that runs Pi
- **THEN** its `skill_prefix` is `/skill:`
