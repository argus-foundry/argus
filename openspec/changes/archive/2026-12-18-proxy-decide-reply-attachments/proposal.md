## Why

Takk v1.7.1 lets reviewers paste screenshots into Decide replies even when browser draft storage fails. Argus serves Decide through a fixed route allowlist, which must include the staged upload and receipt image routes for pasted screenshots to work in both the Projects frame and standalone Decide.

## What changes

- Pin the embedded Takk module to v1.7.1.
- Forward the two image routes with the existing scoped browser-session and origin handling. Give each upload a 2.5 MiB proxy budget and preserve Takk's framing and image-preview policy.
- Verify that revision comparison and redaction from Argus's v1.6.0 integration still work after the bump.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `board-decision-page` covers the screenshot upload and receipt image proxy contract.

## Impact

The web Projects frame and browser Decide launches from the local TUI share the updated proxy. The TUI's native board display uses its existing Takk snapshot. The native macOS Decide sheet uses separate Argus REST routes.
