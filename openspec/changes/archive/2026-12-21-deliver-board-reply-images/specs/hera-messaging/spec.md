## ADDED Requirements

### Requirement: Decide reply images accompany Hera board notices

Argus SHALL persist each Decide reply image's board, item, receipt principal and action, attachment ID and position atomically with the Hera notice. Authorized `hera_inbox` and `hera_get_messages` reads SHALL return images in receipt order as MCP image blocks with adjacent text identifying the message and item, original media type and byte size. Argus SHALL use Takk's agent representation, including the original when it already fits.

#### Scenario: Agent reads a decision, FYI or work-item reply

- **WHEN** Takk delivers Decide feedback with images for a role's board
- **THEN** Argus SHALL store the references with the relayed reply and SHALL retain them across notice retries and restarts
- **AND** both Hera body-reading tools SHALL include the image blocks for readers authorized to see those messages

#### Scenario: An image is unavailable

- **WHEN** Takk cannot supply a referenced image, including after redaction
- **THEN** the tool SHALL report the image as unavailable in text and continue returning the message and other available images

#### Scenario: A client shows the notification or history as text

- **WHEN** a message with images reaches the PTY or bridge doorbell, TUI inbox history or the REST message history consumed by macOS
- **THEN** it SHALL include a text attachment marker
- **AND** history reads SHALL preserve unread state

#### Scenario: Archiving forwards a board reply

- **WHEN** an archive forwards an unread board reply to a coordinator
- **THEN** the resulting digest SHALL identify the attachment and carry its references so the coordinator receives the same images through Hera MCP

#### Scenario: An agent recovers a shortened reply

- **WHEN** an authorized client requests a full feedback receipt through the Argus REST endpoint
- **THEN** the receipt SHALL include the metadata for any images still available in Takk
