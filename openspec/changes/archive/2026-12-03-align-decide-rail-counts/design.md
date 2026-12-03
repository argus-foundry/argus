## Context

Aurora v0.3 groups rail counts and reserves room for the queued response or attention dot. The desktop rail also needs space for common coordinator and task names.

## Goals and scope

Use the shared Decide roster in the desktop rail and phone drawer. This presentation change has no REST contract changes and applies to the standalone web page.

## Decisions

- Share segment widths across the roster and legend. Allow them to grow together for wider counts.
- Put the attention dot before the count group and hide it with CSS while retaining its slot.
- Scale the desktop rail with the viewport. Keep the existing drawer breakpoint.

## Risks and tradeoffs

Validate names and count alignment at 1440px and check the main pane at 1280px with annotations open.
