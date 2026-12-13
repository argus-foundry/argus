## Context

v147 used CSS to react directly to book posture. v148 made both CSS and navigation depend on a JavaScript class. On the physical Duo, v148 stopped responding to folding. The device's exact media query and event behavior has yet to be measured.

## Goals

- Let CSS activate the native split directly while preserving the full-width shell.
- Keep Projects navigation aligned to CSS when browser event delivery differs.
- Let the device report both APIs and the live layout without remote Web Inspector.

## Decisions

- Put split styles in a media-gated style block. Allow JavaScript to enable it explicitly when only the segment rectangles report a split.
- Use a CSS marker and a resize observer to let Projects follow the browser's native evaluation even when JavaScript receives no media-query change event.
- Gate the read-only overlay by a URL flag and local preference. Read computed segment values independently of Argus layout overrides.

## Risks and trade-offs

Chromium can exercise CSS transitions with JavaScript signals suppressed. Physical iPhone Duo verification still depends on running the build on the device.
