## Context

Board todos track future team work. The human board already submits revision-checked responses and delivers durable feedback to the coordinator's Hera inbox.

## Goals / Non-Goals

- Give Aaron a durable way to authorize an individual todo through Decide and the TUI.
- Follow-up `mac-board-todo-start` covers the native macOS board when that client gains a board. Today the web entry point opens Decide.
- The coordinator handles worker dispatch and owns the final disposition.

## Decisions

- Store an optional `started_at` timestamp independently of terminal resolution. This keeps started todos in open counts and recovery, preserves archive safeguards, and retains the approval timestamp in resolved history. A terminal resolution would remove the todo from those paths.
- Reuse the existing human board action batch. Commit the timestamp, new revision, receipt and self-addressed coordinator notice together. Replays return the receipt even after resolution. The existing notifier delivers the notice.
- Keep trigger and deferral metadata as authored. Started takes precedence over readiness on the visible row. Existing todo attention rules keep the item quiet. A started todo retains its kind and the coordinator can edit its details.
- Add a focused-board binding for Start it and use the existing TUI board mutation callback. Decide queues the action alongside other responses.

## Risks / Trade-offs

- Two clients can approve the same todo concurrently. The revision advances on start and the transition runs only once. The action receipt makes a lost response safely retryable.
- A coordinator can close the todo before an uncertain browser submit retries. Replay counts the original receipt as accepted and snapshot reconciliation returns the current board.
