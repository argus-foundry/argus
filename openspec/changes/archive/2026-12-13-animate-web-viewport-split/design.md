## Context

Native CSS can react to a posture change before JavaScript receives a notification. v149 uses a CSS marker to keep navigation aligned with native layout.

## Goals

- Animate already visible rails and detail panes in both directions.
- Preserve the live terminal and established CSS layout behavior.

## Decisions

- Remember pane bounds when the layout is stable. After a split state change, apply the new layout and animate the panes from their previous visual positions and widths using compositor transforms.
- Suppress the motion for initial layout and reduced-motion users. Finish pending terminal sizing after transforms settle so the PTY sees its final geometry.

## Risks and trade-offs

A new posture can supersede running motion. Cancel the earlier transition before applying a new one so its completion cannot refit against an obsolete layout.
