## Why

Repeated Decide launches from Argus open duplicate browser tabs and interrupt work already underway on the board.

## What Changes

- Reuse and raise a matching Decide tab in the default macOS browser, with a bounded attempt and the existing URL opener as fallback.
- Let a reused Decide page apply a fresh launch and select the requested board or item in place, preserving drafts.

## Capabilities

### Modified Capabilities

- `board-decision-page` gains native tab reuse and in-page relaunch.

## Impact

- The TUI board shortcuts share one native Decide opener. There is currently no native macOS app, CLI, or notification entry point that opens Decide.
- The shared page handles reused launches without changes to the REST API or to browser-initiated web and phone launches.
