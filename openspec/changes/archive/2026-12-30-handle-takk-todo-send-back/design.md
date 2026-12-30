## Context

`2026-12-24-add-board-action-send-back` handled Send back on actions. Takk v1.17.0 adds todo kind version 4 (a data-only schema migration repins open todos) with the same `returned` state.

## Decisions

- An agent withdraws a sent-back todo with Takk's `dropped` transition, which todos keep from `returned`, so it stays visible to the human's history like any dropped todo. Actions keep using `dismiss`, their only not-done transition.
- "Needs you" totals already use Takk's `ready` action count, which excludes pending triggers. Only `decide-items`' action count changes. Rail columns and TUI tabs keep counting pending actions, as Takk's do.
- A `[board] url` server older than v1.17.0 rejects `send_back` on a todo itself; Argus adds no version check.

## Non-Goals

- A Send back control in the macOS app, the web Inbox or (for any kind) the Theia workspace. Named follow-up, unchanged from actions.
- "N waiting" wording in Argus's own clients. Takk's Decide page shows it.
