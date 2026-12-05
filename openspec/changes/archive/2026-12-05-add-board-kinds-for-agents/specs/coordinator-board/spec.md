## ADDED Requirements

### Requirement: Agents can read the board's kinds

The MCP tool `hera_board_kinds` SHALL return the kinds that are on for the caller's board, read live from Takk: for each, the key to pass as `kind` (Argus's task kind appears as `task`), its label, the human's guidance and its authored fields. Kinds the human switched off or deleted SHALL be absent. A coordinator reads its own board; a caller without a board reads the installation-wide list. When the board is disabled the tool SHALL return the same "board disabled" error as the other board tools.

#### Scenario: Built-ins and a custom kind

- **WHEN** the human added a custom kind and an agent calls `hera_board_kinds`
- **THEN** the result lists the built-in kinds, `task` and the custom kind with its guidance

#### Scenario: Switched-off kind

- **WHEN** a kind is turned off
- **THEN** `hera_board_kinds` omits it

#### Scenario: Board disabled

- **WHEN** `[board] enabled = false` and an agent calls `hera_board_kinds`
- **THEN** the call fails with the disabled error

### Requirement: Board tools accept any enabled kind

`hera_board_post`, `hera_board_update` and `hera_board_list` SHALL accept the built-in kinds, `task` and any `namespace/name` kind. Takk SHALL decide whether the kind is on. When Takk rejects a kind as unknown, turned off or deleted, the agent SHALL receive Takk's reason.

#### Scenario: Post a custom kind

- **WHEN** a coordinator posts a custom kind that is on for its board
- **THEN** the item is stored in Takk with that kind and appears in `hera_board_list`

#### Scenario: Rejected kind

- **WHEN** a coordinator posts a kind that is not on
- **THEN** the call fails with Takk's explanation of why

### Requirement: Orientation carries the board's kinds

Hera coordinator, sub-coordinator and worker orientation prefixes SHALL include a "Board kinds" section listing the enabled kinds with their guidance, read from Takk when the orientation is built, and SHALL say the list is fixed at spawn and that `hera_board_kinds` is live. When the board is disabled, unavailable or has no kinds, the section SHALL be omitted without error and without a cached copy.

#### Scenario: Section present

- **WHEN** a worker is spawned while the board is available
- **THEN** its orientation ends with a Board kinds section naming each enabled kind

#### Scenario: Board off

- **WHEN** the board is disabled
- **THEN** the orientation has no Board kinds section
