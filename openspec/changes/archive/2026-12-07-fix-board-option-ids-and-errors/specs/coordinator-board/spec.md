## MODIFIED Requirements

### Requirement: Structured board decisions

A `decision` board item MAY carry structured decision data: two to four options, each with an id of ASCII letters, digits and hyphens starting with a letter or digit (at most 40 characters, unique within the item by exact match, never `other` in any letter case), a label (required, at most 80 characters), and a summary, upside and downside (each at most 400 characters); an optional `recommended` option id naming one of the options; and an optional `reason` (at most 400 characters). The item's `body` SHALL serve as the situation text. Structured data SHALL be stored on the item, serialized to at most 16 KiB, and SHALL be rejected on `fyi` items, on resident-approval items, and when any rule above is violated. An item with no structured data SHALL behave exactly as before.

`hera_board_post` and `hera_board_update` SHALL accept `options`, `recommended` and `reason`. `hera_board_update` SHALL keep the stored structured data when `options` is omitted and SHALL clear it when `options` is an empty array. A change to the structured data SHALL be a material edit: it marks the item unread and bumps `updated_at`; an identical resubmission SHALL preserve read state and `updated_at`. `hera_board_list`, the roster board REST route and the TUI SHALL return the structured data and, for resolved items, the recorded `resolution_choice`.

#### Scenario: Post a structured decision

- **WHEN** a coordinator posts a `decision` with three valid options and a recommended id
- **THEN** the item is stored with that structure and is returned unchanged by `hera_board_list`

#### Scenario: Plain decision unaffected

- **WHEN** a coordinator posts a `decision` with no options
- **THEN** the item behaves as a plain decision: `r` reply, `x` dismissal and Enter expansion are unchanged

#### Scenario: Invalid structure rejected

- **WHEN** a post supplies one option, five options, a duplicate id, the id `other` in any letter case, a `recommended` id that names no option, or options on a `fyi` item
- **THEN** the call is rejected and no item is created or changed

#### Scenario: Body-only update keeps options

- **WHEN** a coordinator updates a structured item's body and omits `options`
- **THEN** the options, recommendation and reason are retained and the item is marked unread

#### Scenario: Clearing options

- **WHEN** a coordinator updates a structured item with `options: []`
- **THEN** the item becomes a plain decision

#### Scenario: Structure change is a material edit

- **WHEN** a coordinator changes only an option's downside text on a read item
- **THEN** the item becomes unread and its `updated_at` advances

#### Scenario: Uppercase option ids

- **WHEN** a coordinator posts a `decision` with the option ids `A` and `B` and `recommended` `A`
- **THEN** Argus accepts the ids and sends them to Takk unchanged, and a Takk that refuses them has its reason returned to the caller

## ADDED Requirements

### Requirement: Board validation errors name their cause

When Argus rejects a board request as invalid, the error returned to an agent tool SHALL name the offending field or condition and the rule it broke, and SHALL still identify as the board's invalid-request error. When Takk rejects a request as invalid and gives a message, Argus SHALL include that message whatever it is about. REST board routes SHALL keep their existing coded responses.

#### Scenario: Argus rejects an option id

- **WHEN** a coordinator posts a decision with the option id `not ok`
- **THEN** the error names the option id, the value and the allowed form

#### Scenario: Takk rejects for a reason unrelated to kinds

- **WHEN** Takk answers a board write with code `invalid` and a message about the body
- **THEN** the agent receives that message

#### Scenario: Takk gives no reason

- **WHEN** Takk answers a board write with code `invalid` and an empty message
- **THEN** the error names the operation Takk refused
