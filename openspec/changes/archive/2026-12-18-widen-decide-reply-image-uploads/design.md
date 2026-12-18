## Context

Argus proxies Decide through an exact-path allowlist. Takk v1.8.0 keeps supported originals up to 25 MiB within its canvas limits and derives a smaller copy internally for MCP. The upload and receipt routes and their parameters are the same as in v1.7.1.

## Goals

- Let full-size screenshots reach Takk and preserve the original through the human receipt route.
- Preserve Takk's 25 MiB error by setting the proxy's upload-route limit to 26 MiB.

## Decisions

- Keep the proxy's existing bounded buffering for unknown-length uploads so it can return 413 before contacting Takk.
- Exercise a real pasted PNG in the framed browser suite, including the draft storage fallback, and compare the receipt bytes with the original.
