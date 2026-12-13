## Context

The first split set the app shell width to the left segment and relied on CSS media detection to position the right pane. The iPhone Duo screenshot also shows the regular Projects rail width inside the left half. That observation identifies the fallback layout on the device, but the device’s runtime media query and segment values remain unverified.

## Goals

- Span both segments with one shell while keeping navigation and content within their respective bounds.
- Use browser-reported geometry without inferring a hinge from the viewport width or device name.

## Decisions

- Apply the left segment width to the header, tabs and active rail. Keep the board and terminal aligned to the right segment’s viewport coordinates.
- Keep a shared split state for CSS and navigation. Use CSS segment geometry when the media query matches and use the JavaScript rectangles if the query misses a reported split. Refresh on viewport and posture changes.

## Risks and trade-offs

Emulation can exercise the split layout and the JavaScript geometry path. Visibility and touch behavior on the physical iPhone Duo still need device verification.
