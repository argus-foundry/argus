## Why

Aaron needs a way to authorize work on a board todo and leave it visible until the owning coordinator closes it.

## What Changes

- Add a “Start it” action on the web Decide page and in the Hera TUI board.
- Record the approval and notify the owning coordinator through the existing board feedback path.
- Keep the approved todo open and quiet, with a Started label, until the coordinator resolves it.

## Capabilities

### Modified Capabilities

- `coordinator-board` — durable todo start and TUI controls.
- `board-decision-page` — queue, submit and display a todo start.
- `rest-api` — accept and return todo start through the existing board action batch.

## Impact

The board database and action batch, Hera TUI, Decide page and coordinator guidance.
