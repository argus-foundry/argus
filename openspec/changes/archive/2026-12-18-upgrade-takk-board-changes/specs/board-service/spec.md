## ADDED Requirements

### Requirement: Board edits surface their latest change

Argus SHALL expose optional `change_note` and `reopen_answered` on `hera_board_update` and send them with the authored edit to Takk. Takk SHALL validate the note and reopening eligibility. Argus SHALL enforce existing board ownership and resident approval protections. The Decide proxy SHALL serve `/decide/changes.js` under its existing asset policy and forward `GET /api/v1/items/{item}/change` under the same browser-session scope as item reads.

#### Scenario: Edit an item the human has read

- **WHEN** an authorized author materially edits a previously read item with a change note
- **THEN** Decide shows the change indicator and can retrieve the comparison and note through the Argus proxy

#### Scenario: Reopen an answered decision

- **WHEN** an authorized author materially edits an eligible human-answered decision with `reopen_answered: true`
- **THEN** the same item returns to the unread queue and Decide shows the earlier answer as stale

#### Scenario: Preserve the closed item guard

- **WHEN** an author edits a closed decision without opting in to reopen it
- **THEN** Argus rejects the edit

#### Scenario: Protect a resident approval

- **WHEN** an author attempts to reopen a resident approval through the board update tool
- **THEN** Argus rejects the edit and leaves the approval intact

#### Scenario: Limit comparison access

- **WHEN** a Decide browser session requests a comparison for an item outside its scope
- **THEN** Takk denies access through the proxy

### Requirement: Previous board versions can be redacted

`hera_board_update` SHALL accept optional `redact_previous` with a revision-checked authored edit or by itself for an existing comparison. Redaction-only requests SHALL be available for closed items and leave current item content and revision intact. Argus SHALL enforce existing board ownership and resident approval protections on tool calls. The Decide proxy SHALL forward `PATCH /api/v1/items/{item}` with the scoped review cookie and CSRF header under its existing credential policy. Takk SHALL authorize reviewer redaction and return the redacted comparison without its earlier content.

#### Scenario: Redact while editing

- **WHEN** an authorized author edits an item with `redact_previous: true`
- **THEN** Takk saves the edit and the comparison response reports redaction without returning the previous version

#### Scenario: Redact without editing closed history

- **WHEN** an authorized author sets only `redact_previous: true` on a closed item, or a scoped Decide reviewer confirms redaction of a closed item's comparison
- **THEN** the comparison reports redaction and the current item content, revision and outcome are preserved

#### Scenario: Protect the reviewer route

- **WHEN** a browser session sends an authored edit, lacks valid CSRF or targets a board outside its review scope
- **THEN** Takk rejects the PATCH through the Argus proxy
