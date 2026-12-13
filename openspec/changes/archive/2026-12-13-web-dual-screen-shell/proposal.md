## Why

In book posture on iPhone Duo, Argus can render the rail and board within the left half of the display. Both Tasks and Projects need to keep the full window available while sizing their navigation and content to the two segments.

## What changes

- Keep the app shell full width and constrain its navigation to the left segment.
- Use the two reported segment rectangles when the CSS query is unavailable.

## Capabilities

### New capabilities

### Modified capabilities

- `mobile-pwa` requires a full-width app shell and a split when JavaScript supplies the two segment rectangles.

## Impact

The web SPA and installed PWA share the change. The API contract is unchanged, so the TUI and macOS clients need no follow-up.
