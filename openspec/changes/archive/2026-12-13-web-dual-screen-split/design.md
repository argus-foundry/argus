## Context

Tasks uses a single-column rail and a viewport-sized detail overlay. Projects has a width-and-height breakpoint for its rail and board. Task detail also uses the visual viewport to keep the composer above the iOS keyboard.

## Goals / non-goals

- Fit Tasks and Projects navigation in the left segment and their active content in the right segment, including when the two segment widths differ.
- Keep task selection, Projects state and the terminal attachment across posture-only changes.
- Non-goals include TUI and macOS parity work, stacked-segment layouts and a device-specific manual layout override.

## Decisions

- Use `(horizontal-viewport-segments: 2)` for both layout and navigation behavior. Place each pane at its reported segment width and align the right pane to the reported right segment’s left edge, leaving the hinge gap empty. Let the live terminal’s resize observer refit it without restarting the session.
- Treat a segmented viewport as wide for Projects coordinator board selection, even below its ordinary breakpoint. A session opened from Projects uses the right segment in this posture. Ordinary Projects sessions follow the current single-viewport behavior from master.
- Keep the existing iOS visual viewport handling when the keyboard changes available height. Make the Tasks rail independently scrollable in the split and retain the existing list and detail DOM so folding does not rebuild the view.

## Risks / trade-offs

- Safari’s preview may expose only a continuous viewport in the fully flat posture or installed PWA. Verify on-device and use the current responsive flow when the side-by-side media query does not match.
- Changes to the in-flight restore-view and Projects session flows can affect view state or positioning. Rebase onto master before release and run the relevant browser regressions on the rebased branch.
