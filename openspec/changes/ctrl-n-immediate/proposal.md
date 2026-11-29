## Why

Ctrl+N is an explicit request to repair the current pane, but the automatic rerender's keep-place gates can defer it indefinitely. The forced action should evaluate immediately without waiting for scroll position or automatic retry timers.

## What changes

- Bypass the scrolled-up hold for explicit rerenders in Tasks and Hera, including remote TUI requests.
- Queue blocked explicit requests in either tab and retry on each UI tick without automatic dwell or backoff.
- Preserve automatic rerender timing and work-loss protections pending the coordinator's safety decision.
- Log the forced immediate path and cover it with regression tests.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `agent-view`: Explicit rerenders bypass scroll-position timing holds.

## Impact

Shared TUI rerender handling, daemon REST resize handling, tests, and terminal gotchas. Web and macOS have no explicit rerender control.
