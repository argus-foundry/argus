## Why

The iPhone Duo now splits Tasks and Projects correctly in book posture. A short transition will make it easier to follow the active content as the rails and detail panes move between layouts.

## What changes

- Ease the visible panes into their new positions and widths when a live view enters or leaves the split.
- Respect reduced motion and refit the existing terminal after the transition.

## Capabilities

### New capabilities

### Modified capabilities

- `mobile-pwa` defines the fold and unfold motion and terminal fit timing.

## Impact

The web SPA and installed PWA share this presentation change. The daemon API is unchanged, so TUI and macOS need no follow-up.
