## Why

The split changes on the physical iPhone Duo, but v150's JavaScript-driven motion is invisible. The diagnostics must show which events the device actually delivers.

## What changes

- Animate the native media-query layout directly in CSS while preserving reduced motion and initial layout.
- Add a timestamped event history to the opt-in diagnostic overlay.

## Capabilities

### New capabilities

### Modified capabilities

- `mobile-pwa` specifies CSS-driven motion and the viewport event history.

## Impact

The web SPA and installed PWA share the change. The daemon API, TUI and macOS clients are outside its scope.
