## Why

Aaron keeps Decide open while working. Board changes currently require a refresh, interrupting review and risking the loss of response context.

## What changes

- Apply incoming board changes automatically while preserving the active card, scroll position, focus and local work.
- Keep externally resolved cards visible until board navigation and preserve their notes for copying.
- Show edited content immediately and require explicit reconfirmation of any affected draft.
- Show a reload fallback only when live updates are paused.

## Capabilities

### Modified capabilities

- `board-decision-page` gains live reconciliation and explicit draft reconfirmation.
- `rest-api` exposes a scoped Decide invalidation stream.

## Impact

The daemon reuses its SSE event bus. The standalone web page serves both phone and TUI-launched Decide sessions. The TUI also has a native board view with its own refresh path.
