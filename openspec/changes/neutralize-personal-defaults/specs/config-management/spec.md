## MODIFIED Requirements

### Requirement: Default configuration

The system SHALL provide a baseline configuration with sensible defaults so that an instance with no stored settings is fully usable. The baseline SHALL NOT contain any individual's name, personal file path, personal model choice, or personal secret name.

#### Scenario: Default backend selection

- **WHEN** a default configuration is produced
- **THEN** the default backend SHALL be `claude`

#### Scenario: Built-in backends present

- **WHEN** a default configuration is produced
- **THEN** it SHALL include backend entries for `claude`, `codex`, `pi`, `opencode`, and `antigravity`, each with a command template
- **AND** the `opencode` entry SHALL use the full interactive `opencode` command with `--prompt` as its prompt flag, submitting the initial prompt when its model is ready; launch-time auto approval is governed by agent execution rather than stored in the template
- **AND** the `antigravity` entry SHALL use the bare `agy` command with `--prompt-interactive` as its prompt flag; permission flags are governed by agent execution rather than stored in the template
- **AND** the `pi` entry SHALL carry no model, and the `codex` entry SHALL carry no environment-variable mapping

#### Scenario: Existing OpenCode default is upgraded

- **WHEN** an existing backend row has the exact previous built-in command `opencode mini` and prompt flag `--prompt`
- **THEN** Argus SHALL update its command to `opencode` on database open
- **AND** a row with a customized command or prompt flag SHALL remain unchanged

#### Scenario: Projects map initialized

- **WHEN** a default configuration is produced
- **THEN** the projects collection SHALL be non-nil (an empty, ready-to-populate map) rather than nil

#### Scenario: Default UI preferences

- **WHEN** a default configuration is produced
- **THEN** the UI theme SHALL be `default`, elapsed-time display and icons SHALL both be enabled, and the spinner style SHALL be `progress`

#### Scenario: Default service ports

- **WHEN** a default configuration is produced
- **THEN** the knowledge base port SHALL default to `7742` and the REST API port SHALL default to `7743`

#### Scenario: Board human name is derived

- **WHEN** a default configuration is produced
- **THEN** `board.human_name` SHALL be empty, and the daemon SHALL resolve the displayed name from the macOS account full name, else git `user.name`, else `You`

### Requirement: Default Metis vault path

The system SHALL NOT assume a knowledge-base vault. The default `kb.metis_vault_path` SHALL be empty, and a vault SHALL be used only after the user chooses one, from Obsidian/iCloud vault discovery or by entering a path.

#### Scenario: No vault by default

- **WHEN** a default configuration is produced
- **THEN** `kb.metis_vault_path` SHALL be empty

#### Scenario: Discovery still offers candidates

- **WHEN** the user opens the vault path setting on a machine with an iCloud Obsidian vault
- **THEN** that vault is offered as a candidate but is not selected until the user confirms
