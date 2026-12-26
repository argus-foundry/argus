## Why

Takk v1.15.0 releases Send back and narrows the Decide "items left" number to what waits on the person.

## What Changes

- Pin embedded Takk to v1.15.0, replacing the pseudo-version used for Send back.
- Items left counts only decisions, FYIs and actions.

## Capabilities

### Modified Capabilities

- `board-decision-page`: what the items-left number counts.

## Impact

`go.mod`, `go.sum` and a browser test. No vendored viewer asset changed.
