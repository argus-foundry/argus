## Why

After v148 moved split activation into JavaScript, folding an iPhone Duo no longer changed the Argus layout. The device has no attached Web Inspector, so it needs a way to report what the browser exposes.

## What changes

- Restore native CSS activation for side-by-side segments while preserving the full-width shell and geometry fallback.
- Add a locally persisted opt-in overlay for viewport and layout diagnostics.

## Capabilities

### New capabilities

### Modified capabilities

- `mobile-pwa` covers native activation without JavaScript posture events and the diagnostic overlay.

## Impact

The web SPA and installed PWA share the change. The wire contract is unchanged, so no TUI or macOS work is needed.
