# Install and repair Apple Intelligence task naming

## Why

The Go installer does not build the adjacent Swift helper. Even after manual installation, the on-device model returned short titles with spaces (including `dark mode - settings`, `crash fix`, and `naming issue`) that Argus rejected as invalid slugs.

## What changes

- Make `make install` the documented complete source install. Keep bare `make` build-only and `go install` as the Go-only alternative.
- Install the optional adjacent Apple naming helper on eligible Apple silicon Macs. A helper build failure warns without undoing the Go installation or replacing a working helper. Keep the explicit helper-only target and preserve the signed deployment flow.
- Route shared source self-update through `make install`. Preserve daemon restart on successful installation, including when the optional helper fails.
- Normalize only short, single-line title candidates from Apple Intelligence before the existing slug validation. Leave backend response handling unchanged.

## Frontend parity

Naming stays on the shared task-creation path. TUI and web Settings use the shared updater and its existing output and restart contract; no REST or SSE changes. Native macOS task creation also gets the naming fix. A native macOS self-update control remains a follow-up.
