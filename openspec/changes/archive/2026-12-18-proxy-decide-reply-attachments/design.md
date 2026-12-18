## Context

Takk PR #86 mounts one binary PUT per image and one GET per receipt image. Takk v1.7.0 owns image validation, scoped authorization, receipt storage and MCP image delivery. The Argus proxy owns the public route allowlist and already forwards the scoped review cookie and browser headers.

## Goals and non-goals

- Enable image replies and protected image previews through the Argus browser origin.
- Follow-up — native macOS Decide screenshot replies and receipt image previews. The SwiftUI composer uses separate REST routes and needs its own attachment support. Local TUI Decide links already use the browser flow.
- Follow-up — image content in native Hera agent delivery. Takk supplies image content through its own MCP delivery, whereas Argus's native Hera adapter consumes receipts to build text notices.
- Follow-up — Takk draft image storage in WebKit. Playwright WebKit fails to store Takk v1.7.0's draft blob in IndexedDB before issuing the upload. The framed paste regression runs in Chromium, and the Go tests exercise the shared proxy in both directions.

## Decisions

- Match the upstream PUT and GET methods and precise path shapes. Apply the 2.5 MiB proxy cap before forwarding a staged upload, including when its length is unknown. Takk independently enforces its 2 MiB image limit.
- Reuse the proxy's existing cookie filtering, origin forwarding, navigation refresh and response handling. Takk supplies the image preview and frame policy in its CSP.
- Run the existing revision comparison and redaction regression tests from the v1.6.0 integration against the new pin.

## Risks and tradeoffs

- A large request with an unknown length can cross the proxy limit while it is being read. Read the upload within the cap before forwarding so the caller receives a 413 and Takk receives no partial upload.
- The module upgrade runs Takk's SQLite migration. Exercise embedded startup and restart against a disposable store.
