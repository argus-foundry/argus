## Context

The live roster contains a valid `J` parent link from `ml-segments-product-guides` to `product-releases`. The parent worker and child coordinator share a task, and both orchestrators have stored pins. The TUI and web builders place pinned orchestrators before processing the parent’s worker rows, which leaves a top-level child header and a same-named bridging row.

## Goals / Non-Goals

Show each worker-bridged coordinator at its canonical parent in Projects. Apply the rule to existing stored rosters and preserve the root pin for a later detach.

**macOS follow-up — combine the bridge role and child team in one sidebar row.** The macOS builder already excludes a bridged child from its root list. Expanding the bridge can show the worker and its child team with identical labels on consecutive nested rows.

## Decisions

Apply the precedence in the rail builders using the canonical worker bridge they already use to nest agents. The TUI counts a matching pinned root only when it qualifies for pinned placement. The web tree determines the same from the roster’s bridge parent role. The macOS builder already excludes resolved bridged teams from its roots.

## Risks / Trade-offs

A stored root pin is inactive while its team is worker-bridged. Test both parent expansion states and detaching the moved team to cover the placement transitions.
