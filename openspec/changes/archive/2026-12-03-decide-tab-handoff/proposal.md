## Why

Tapping Done on a phone queues the action without the visible confirmation and focus transfer used by decisions. FYI dismissal and todo completion take the same immediate path.

## What changes

- Share the decision hand-off for individual card completions, with a checked receipt and an arrival tag that names the current tab.
- Preserve Undo and the fade-only reduced-motion behavior. Cover phone taps at 390 px.

## Capabilities

### Modified capabilities

- `board-decision-page` covers card completion and progress across all tabs.

## Impact

The web Decide page and browser tests change. The TUI and macOS have their own board interfaces and continue to use the existing daemon contract.
