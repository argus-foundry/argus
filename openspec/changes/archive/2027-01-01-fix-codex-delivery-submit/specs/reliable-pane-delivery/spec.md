## ADDED Requirements

### Requirement: Codex deliveries are pasted and confirmed

For a backend family that declares bracketed-paste delivery, the system SHALL write the delivery text as one bracketed paste with escape bytes removed from the text, and SHALL write Enter separately afterwards. Codex SHALL declare it; families that do not SHALL receive the same bytes as before.

When the message was visible in the Codex input box before Enter, the system SHALL record the delivery as submitted only once the message is no longer in that box, and output activity alone SHALL NOT count. While it remains, the system SHALL retry Enter within the existing attempt limits. When the message was not visible in the box, output advancement SHALL remain the fallback. A copy of the message in the conversation history SHALL NOT be mistaken for the input box.

When a pending delivery's text is already in the box, the system SHALL send Enter without writing the text again.

#### Scenario: Message submits without a person

- **WHEN** a Hera message is delivered to an idle, unfocused Codex session
- **THEN** the text arrives as a bracketed paste, Enter follows, and Codex starts a turn

#### Scenario: Enter became a new line

- **WHEN** Codex redraws after Enter but the message is still in its input box
- **THEN** the delivery is not recorded as submitted and Enter is sent again

#### Scenario: Submitted message shows in history

- **WHEN** the message appears in the conversation history and the input box no longer holds it
- **THEN** the delivery is recorded as submitted

#### Scenario: Text left from an earlier attempt

- **WHEN** a later pass finds the pending delivery's text already in the box
- **THEN** only Enter is sent

#### Scenario: Message contains a paste terminator

- **WHEN** the delivery text contains an escape sequence that would end a bracketed paste
- **THEN** its escape bytes are removed and the whole message stays inside one paste

#### Scenario: Claude delivery

- **WHEN** a message is delivered to a Claude session through the terminal
- **THEN** the bytes written and the submission check are unchanged
