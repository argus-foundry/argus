## Context

The SPA defaults to Tasks. Projects has a separate one-shot flag for returning from linked boards. Argus advertises the same-origin root as the Takk return URL.

## Goals / Non-goals

Restore the SPA tab and eligible selection on startup and board return. The UI keeps using the existing task and roster endpoints. See the proposal for client scope.

## Decisions

- Save the active tab and its selection in browser storage as navigation takes place. Keep Projects tree state in its existing key. Honor the old one-shot Projects flag only when upgrading without a saved view.
- Reopen details after authenticated snapshots load. Resolve Tasks against the active list and Projects roles against the current roster and active tasks. Include coordinator boards when the wide pane is available.
- Let explicit task and share links take precedence. Keep a pending restore across an offline launch and discard it once the user navigates.
- Keep Argus’s same-origin root as the Takk return URL.

## Risks / trade-offs

- A stale task or role can outlive its browser record. A successful snapshot establishes eligibility before reopening the selection.
- Storage access can throw. A failed read or write leaves normal SPA navigation available.
