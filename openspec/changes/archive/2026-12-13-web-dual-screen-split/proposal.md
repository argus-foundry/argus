## Why

On an iPhone Duo used like an open book, Argus should keep navigation on the left and the active terminal or board on the right. The browser can report the fold position so both panes fit their usable screen area.

## What changes

- Use exact browser-reported geometry when a single Argus window spans two side-by-side viewport segments.
- Keep the Tasks list or Projects rail usable on the left while the current task details, terminal or Projects board occupies the right.
- Relayout the current view when the reported segments change. Use the current responsive layouts whenever the browser reports a continuous viewport or stacked segments.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `mobile-pwa` gains a two-segment Tasks and Projects layout.

## Impact

- Scope covers the web SPA and installed PWA shell, with browser regression tests and a service worker cache version bump.
- Non-goals include TUI and macOS changes. This enhancement uses the existing REST and terminal session contracts.

## Safari support and device check

- WebKit documents a Safari 27.1 developer preview for the iPhone Duo with modern CSS segment media queries and environment variables plus `window.viewport.segments`. The preview is behind feature flags. The documented side-by-side posture is partially folded like a book. [WebKit’s Safari 27.1 notes](https://webkit.org/blog/18486/webkit-features-for-safari-27-1/)
- The older `screen-spanning` and `env(fold-*)` names come from an early Edge experiment. The iPhone Duo can also present a wide continuous viewport or two independent narrow windows, neither of which identifies a hinge within the current page. [Microsoft’s migration notes](https://devblogs.microsoft.com/surface-duo/foldable-css-javascript-edge-96/) and [WebKit’s viewport measurements](https://webkit.org/blog/18486/webkit-features-for-safari-27-1/#viewport-sizes).
- On Aaron’s device, open one Argus window across the inner screen and compare book, fully flat, closed and laptop postures in Safari and the installed PWA. Compare the default configuration with the `Viewport Segments API` and `Device Posture API` flags enabled under Settings → Apps → Safari → Advanced → Feature Flags. In Web Inspector, record `matchMedia('(horizontal-viewport-segments: 2)').matches`, `matchMedia('(vertical-viewport-segments: 2)').matches`, and `window.viewport?.segments`. Safari and standalone PWA behavior on this device remains to be verified. A fully flat posture that reports a single segment will use the existing responsive layout.
