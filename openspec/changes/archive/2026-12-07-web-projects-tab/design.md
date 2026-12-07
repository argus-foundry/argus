## Context

`GET /api/hera` is built from `heramodel.BuildModel`, the same read model the TUI rail uses. Rail layout rules live in `internal/tui/hera/rail.go`, which the API and the SPA cannot import.

## Decisions

- **Tree layout is reimplemented in a small pure JS module** (`static/vendor/projects.js`) over the roster JSON, covered by `node --test`. Alternative: serve pre-built rows from the daemon; rejected because fold and filter state are client-side.
- **Coordinator prompt wrapping moves into `agent.SpawnHeraCoordinator`**: an empty `TaskPrompt` means "orientation for the final (de-collided) orchestrator name, then the role prompt". TUI and REST share it. This also fixes the orientation naming the pre-de-collision name.
- **Framing is detected, not configured**: the page sends `HEAD /decide` and reads `Content-Security-Policy` / `X-Frame-Options`. If Takk later allows same-origin framing, the pane frames it with no Argus change.
- **Wide means `min-width: 660px` and `min-height: 500px`**, so both unfolded iPhone Duo orientations are wide while landscape phones are not.

## Risks / Trade-offs

- The JS layout can drift from the Go rail. Mitigated by tests that name the rail rule they mirror.
- Framed Decide was verified against a locally patched Takk v1.4.3 (`frame-ancestors 'self'`), not yet against a release. There, "Submit & close" cannot close a frame; hiding it when framed is requested from Takk.
