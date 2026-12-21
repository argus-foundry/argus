## Context

Takk's integration notice points to a receipt. The receipt carries ordered image metadata. Argus currently discards it when rendering durable Hera mail.

## Goals / Non-Goals

**Goals:** Preserve attachment references for decisions and other Decide feedback, and deliver agent-sized images alongside the authorized messages. Show a text marker in doorbells, the TUI inbox and REST history consumed by macOS.

**Non-Goals:** Embedding image previews in Argus history, building a Hera message viewer for the web workspace, recovering images into previously bridged messages, and expanding `hera_board_list` into reply history.

## Decisions

- Store board, item, principal, action, attachment ID, position, original media type and byte size in the same transaction as the notice. Takk retains ownership of the image bytes.
- Fetch images by stored reference after Hera message authorization. Use Takk's agent representation, which can reuse the original when it fits. Preserve the existing message body and add adjacent MCP text and image blocks. Include the message ID so attachments from separate messages remain distinguishable.
- Use the same text marker in TUI and REST history. Add the marker to the shared notifier input for PTY and bridge doorbells.
- Carry attachment references into the archive digest when it summarizes an unread board reply. Preserve the original receipt keys so Takk redaction covers both messages.
- Include current attachment metadata in the authenticated REST feedback receipt used to recover shortened notes and annotations.

## Risks / Trade-offs

- Takk can redact or remove images after Argus stores the reference. Report unavailable images individually and retain the rest of the message.
- Image reads can take time during an outage. Bound fetch time for the batch and include text for images that could not be loaded.
