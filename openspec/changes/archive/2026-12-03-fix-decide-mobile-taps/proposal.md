## Why

On phones, the sticky submit bar can cover a decision choice after scrolling. A tap at that choice's position reaches the footer and can leave the response unselected.

## What Changes

- Give the decision board a scroll area above the submit controls on phones.
- Keep answer hand-off, waiting cards, and progress navigation usable by touch.

## Capabilities

### Modified Capabilities

- `board-decision-page` gains touch interaction requirements for the mobile board.

## Impact

The standalone Decide web page and its browser tests change. The REST contract is unaffected, so the TUI and native macOS clients require no parity work.
