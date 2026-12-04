## ADDED Requirements

### Requirement: Inline backend model caret navigation

While the backend default model editor is active, Left and Right SHALL move a visible caret by one Unicode code point, clamped to the buffer bounds, without moving Settings focus or changing tabs. The caret SHALL start at the end of the current model. Typing and pasting SHALL insert at the caret and advance it after the inserted text. Backspace SHALL remove the code point immediately before the caret, or do nothing at the beginning. Enter SHALL save the edited model and Escape SHALL discard the draft.

#### Scenario: Correcting the Pi default model in place

- **GIVEN** the Pi backend has a default model of `provider/modl`
- **WHEN** the user opens the default model editor, presses Left once, types `e`, and presses Enter
- **THEN** the saved model is `provider/model` and focus remains on the backend row

#### Scenario: Editing at the buffer boundaries

- **WHEN** the user presses Left or Backspace at the beginning of the buffer
- **THEN** the caret stays at the beginning and the draft is unchanged
- **WHEN** the user presses Right at the end of the buffer
- **THEN** the caret stays at the end and the draft is unchanged

#### Scenario: Pasting and cancelling

- **WHEN** the user moves the caret into the middle of the model, pastes text, and presses Escape
- **THEN** the pasted text appeared at the caret in the draft and the stored model is unchanged

#### Scenario: Navigating once editing is closed

- **WHEN** no inline editor is active and the user presses Left from the Settings pane
- **THEN** focus returns to the Settings rail
