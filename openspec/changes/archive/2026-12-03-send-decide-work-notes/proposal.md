## Why

Decide currently requires a work action before a note on an action or todo can be sent. Aaron needs to give the coordinator feedback while the item stays open.

## What Changes

- Queue a nonblank note on an action or todo even when no work action is selected.
- Include note-only responses in review, copy, and submission.
- Preserve notes for copying when an item closes before delivery.

## Capabilities

### Modified Capabilities

- `board-decision-page` covers work notes in the shared queue and recovery.
- `rest-api` covers receipt-backed work feedback.

## Impact

The standalone Decide page and its existing board response endpoint change. TUI and web launchers use the same page. The macOS board has no Decide response editor. A native editor remains a separate macOS Decide parity follow-up.
