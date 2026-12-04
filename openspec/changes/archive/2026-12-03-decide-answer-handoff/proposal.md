## Why

The next Decide question appears so quickly after an answer that readers can miss the change. The approved Hand-off motion gives the queued answer a visible receipt and points to the next question.

## What Changes

- Animate lock-in, receipt folding and arrival of the next card, with a fade for reduced motion.
- Show position, progress dots and previous/next controls for the current tab.
- Hold input and live painting during the answer transition so focus and queued responses remain consistent.

## Capabilities

### New Capabilities

### Modified Capabilities

- `board-decision-page` gains an answer transition and visible card navigation.

## Impact

The daemon serves the transition on the existing Decide web page, including when Argus launches it from a native frontend. Independent TUI and macOS navigation is outside this browser change. No REST contract changes are needed.
