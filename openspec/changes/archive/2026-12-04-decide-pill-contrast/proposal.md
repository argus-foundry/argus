## Why

The Blocking label on Decide action cards blends into its orange pill because the Aurora surface color is almost transparent.

## What Changes

- Use an opaque, dark foreground for the Blocking pill across phone and desktop layouts.
- Cover the rendered label and its contrast in Playwright.
- Bump the service worker shell cache version as required for static asset changes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `board-decision-page` gains an explicit contrast requirement for the Blocking pill.

## Impact

The change affects the standalone web Decide page, its browser tests, and the PWA shell cache.
