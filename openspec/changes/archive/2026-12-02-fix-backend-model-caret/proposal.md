# Move the caret in the backend default model editor

## Why

In TUI Settings → Backends, the `m` editor consumes Left and Right without moving the caret. Fixing a typo in a Pi model ID therefore requires deleting and retyping the suffix.

## What Changes

- Make Left and Right move a visible text caret while editing a backend's default model, including Pi. Apply this to the shared editor rather than special-casing Pi.
- Insert typed and pasted text at the caret. Backspace removes the character before it. Preserve end-of-text placement on entry, Enter to save, and Escape to cancel.
- Keep ordinary Settings navigation unchanged outside the editor. Document the structural arrow behavior in TUI help and the README key reference.

## Non-Goals

- **Web and macOS backend editor parity:** Neither surface uses this TUI editor. Adding or changing backend editing controls on those surfaces is out of scope; the REST contract and persisted backend configuration do not change.
- No changes to other Settings editors or model resolution.
