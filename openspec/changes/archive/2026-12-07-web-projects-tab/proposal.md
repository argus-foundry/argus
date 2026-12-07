## Why

The web app's Projects tab is a flat stack of cards with status dots. It does not mirror the TUI rail (grouping, nesting, glyphs, colours), cannot reach a coordinator's board, and cannot start a project. Aaron approved a redesign mockup (v3); this change builds it.

## What Changes

- The PWA Projects tab becomes a coordinator tree grouped like the TUI rail (Pinned, one open kanban group at a time, Freelance, Archive), with nesting, partial-fold reveal of blocked agents, filter, and jump-to-next-waiting.
- Narrow screens: tapping a coordinator opens its Takk Decide board; folds, open group, scroll and the active tab survive the round trip.
- Wide screens: a rail on the left, the selected coordinator's board on the right (framed when Takk allows it, otherwise a link-out), and joined sessions cover the right pane only.
- New `POST /api/hera/orchestrators` starts a coordinator from the web ("+ Project"), reusing the TUI's spawn path.
- `GET /api/hera` gains the fields the tree needs: role pin/plan/activity/PR/board-urgency fields and orchestrator agent count and recursive cost.
- Colours are the TUI theme's, defined once as CSS tokens.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `mobile-pwa`: the Projects tab is redesigned.
- `rest-api`: coordinator creation endpoint and roster fields.

## Non-Goals

- No natively drawn board in the web app. Framing depends on Takk sending `frame-ancestors 'self'` on `/decide` (approved; a separate Takk release). A Takk that refuses framing gets the link-out.
- macOS follow-ups (named, not built here): start a coordinator from the app, an embedded or linked coordinator board pane, and use of the new roster fields (pin, planned, board urgency, recursive cost).
- TUI: no behaviour change. It already has the rail and `n` for a new coordinator. Remote-mode TUI coordinator creation over the new endpoint is a follow-up.
- No roster change event; the tab keeps polling `GET /api/hera` every 5 seconds.

## Impact

`internal/api` (roster, new handler, static shell), `internal/agent` (coordinator prompt wrapping moves into the spawn primitive), `internal/board` (cached attention level), `internal/tui/heraactions.go` (calls the shared path), service-worker version.
