## Context

Decide currently polls board snapshots and asks Aaron to apply them. The daemon already emits `hera.board_changed` after committed board mutations and broadcasts it through the SSE event bus.

## Goals / non-goals

- Update visible boards automatically and protect in-progress answers.
- Preserve the standalone page's scoped credentials and existing submit/receipt workflow.
- Native macOS board answering is a follow-up. The scoped stream serves web Decide, including launches from the TUI. The TUI's native board view continues to use its own refresh path.

## Decisions

- Reuse the daemon SSE bus for a scoped, same-origin Decide stream. The general event stream carries data outside the rail-board session's scope. The Decide endpoint sends payload-free invalidations and uses the same bearer header as current board reads. The browser reads it via streaming fetch so the credential stays out of the URL.
- Subscribe before the initial invalidation so the browser can take a fresh snapshot without a startup gap. Coalesce bursts and serialize snapshot application with submit and defer operations. On reconnect, the initial invalidation catches up missed events. Periodic stream invalidations cover rail-only changes that do not publish board-item events.
- A native relaunch in the same browser tab replaces the connection after exchanging the fresh ticket. The previous session's in-flight reads are fenced from the new view.
- Reconcile cards by board and item ID, keeping existing positions and appending new arrivals. Keep the selected board's resolved cards in their existing positions until board navigation and then retain any written feedback using the existing recovery disclosure.
- Track authored content separately from metadata. When content changes on a touched card, retain the original draft and block that response until explicit reconfirmation or clearing. Keep stale annotation anchors recoverable. Preserve immutable uncertain payloads until receipt reconciliation.
- Preserve live controls and focused text inputs where possible. Preserve scroll and the active card when the surrounding row or rail changes.

## Risks / trade-offs

- A newer update can arrive while a snapshot is in flight. Run a follow-up snapshot for any invalidation received mid-read.
- A scoped session can expire while streaming. Limit the stream to the session lifetime and use existing scoped authorization on every snapshot request.
- A stream can fail while Aaron has a draft. Keep the page usable, show Live updates paused – reload, and reconnect with a delay. Clear the fallback after a successful catch-up.
