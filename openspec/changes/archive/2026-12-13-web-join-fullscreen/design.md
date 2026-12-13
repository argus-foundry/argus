## Context

The Projects tab keeps an embedded board mounted underneath the terminal overlay. Wide-layout CSS confines the overlay to the right pane, including sessions opened by the board header.

## Goals / Non-Goals

- Give the board’s joined session the full viewport and keep its return path through **‹ Board**.
- Limit the fullscreen choice to this join source. Native clients and persisted navigation are outside scope.

## Decisions

- Carry the presentation choice through the existing task lookup and apply it when opening the detail view. Each detail open sets its own layout.
- Keep the Projects tab and board mounted during the session so dismissing the overlay reveals the current board without requesting another decision ticket.

## Risks / Trade-offs

- The same detail element opens sessions from other entry points. Cover a subsequent rail join to verify fullscreen does not carry over.
