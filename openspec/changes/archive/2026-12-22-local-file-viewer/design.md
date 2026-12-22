## Context

Argus owns the files and authenticates the web app. The embedded Takk service owns the Decide review cookie and ships the shared file viewer.

## Goals / non-goals

- Open agent files from Decide and the web task terminal on the existing Argus listener.
- TUI parity is a non-goal. It already supports local paths and a link picker.
- macOS local-file viewer is a named follow-up.

## Decisions

- Resolve active and archived task worktrees from SQLite. Include task-owned Claude scratch directories under the daemon user's temp root, known per-session Codex image directories, and Argus's registered artifact storage.
- Check lexical and resolved names against the secret denylist. Resolve symlinks, require paths to stay in their approved root, and open only resolved regular files without following replacement symlinks.
- Exchange the web app's Bearer token for a 15-minute HttpOnly, SameSite Strict cookie scoped to the viewer. Recheck device-token revocation on every cookie-authenticated read. On Decide ticket exchange, issue a separate viewer-scoped cookie backed by the Takk review session and validate it against Takk's current-session endpoint.
- Preview files up to 25 MiB and serve larger files up to 200 MiB. Sandbox active document types and prevent caching of file responses.

## Risks / trade-offs

- Renamed or removed files can disappear between metadata and raw requests. Each request independently validates the file it opens.
- Generic temp folders and paths without a stable association to a task fall outside scope. Agents can copy a shareable file into their worktree.

## Migration plan

Pin the Takk release containing the modal and sync the same JS and CSS into the Argus shell. Bump the service worker cache version and ship together with the API.
