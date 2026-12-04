## Why

The Decide footer crowds four actions and help into a phone-width bar, reducing the space available for the board. Board decision #1261 approved a compact Submit button with an overflow sheet.

## What Changes

- Show one phone-width row with a counted Submit button and an overflow button.
- Move secondary controls and queue help into a dismissible bottom sheet.
- Give the board more room when the queue is empty and keep the last response control reachable by touch.

## Capabilities

### Modified Capabilities

- `board-decision-page` gains a compact phone submission bar and action sheet.

## Impact

- The standalone Decide web page, its service worker shell version, and Playwright coverage.
