## ADDED Requirements

### Requirement: Scoped Decide change notifications

The daemon SHALL offer a same-origin Decide SSE endpoint using the existing event bus and rail-board bearer-session scope. The endpoint SHALL emit payload-free invalidations after connection and on committed board changes, and close when the session expires. Scoped navigation and mixed-item reads SHALL continue to enforce current board visibility.

#### Scenario: Board change signal

- **WHEN** an authenticated Decide client is connected and an item is committed
- **THEN** it receives a change signal carrying no role or item data and can load the latest authorized snapshot

#### Scenario: Scoped access

- **WHEN** a client uses a Decide session
- **THEN** it can open the Decide stream and remains denied on the general event stream
