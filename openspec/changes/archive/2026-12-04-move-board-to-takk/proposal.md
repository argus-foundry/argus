## Why

Argus's coordinator board (decisions, FYIs, actions, todos, Tasks, the Decide page, board summaries in coordinator prompts and standalone task boards) is about 11,000 lines of Argus-only code. Takk (`argus-foundry/takk`) is now a standalone board service with the same item kinds, a REST API, MCP and a Decide page ported from Argus. Keeping two board implementations means every board feature is built twice. Argus should become a Takk client, with users seeing no difference.

## What changes

- Argus pins Takk as a Go module (`github.com/argus-foundry/takk`) at a semver tag. Argus picks up Takk changes only by bumping that pin. `make takk-bump VERSION=vX.Y.Z` and a gotcha document the procedure.
- The Argus daemon hosts Takk in-process from the pinned module on its own loopback listener, with data in `~/.argus/takk/`. Argus reaches it only through Takk's exported Go client over HTTP. An optional config points Argus at an external Takk server instead.
- Every board read and write in the daemon, MCP, REST, archive, Task evidence, resident approval and TUI paths goes through one Argus board adapter backed by Takk. The `hera_board_*` MCP tools, the `/api/hera/.../board/...` REST routes and their response shapes stay the same.
- Each Argus coordinator role (including standalone task-board roles) maps to one Takk board, keyed by role ID, carrying the rail's parent nesting, order, title and visibility.
- Human answers to Takk items become Takk notices. The daemon turns each notice into the existing self-addressed `Aaron (board)` Hera message and delivers it over Argus's own doorbell. Argus does not use Takk's Claude plugin, band or wake-on-idle.
- `/decide` is served by Takk's Decide page through the Argus daemon, so existing URLs, Tailscale access and mobile flows keep working.
- On first start, a one-time, idempotent migration copies existing board data from `~/.argus/data.sql` into Takk, keeping item IDs, timestamps, state and history. The old tables are kept until a later cleanup.
- The SQLite board implementation is deleted once the Takk path is proven.
- Takk gains the capabilities Argus needs (exported packages, board nesting metadata, history import, cross-board counts, inbox and events, trusted origins, a return link and Decide parity) through Takk PRs and release tags. Argus does not keep a parallel implementation.

## Capabilities

### New capabilities

- `board-service`: how Argus hosts, pins, configures, migrates to and fails over around Takk.

### Modified capabilities

- `board-decision-page` uses the proxied Takk shell and Takk's browser session.
- `rest-api` retires Argus's browser session exchange and Decide event stream. It retains master/device board endpoints and returns the proxied Takk launch URL.
- `coordinator-board` keeps privileged receipt recovery behind Argus master/device authentication.

The board behavior in `resident-approvals`, `hera-auto-archive`, `mcp-server`, `hera-view` and `macos-app` keeps its existing requirements with storage specified by `board-service`.

## Non-goals

- macOS board availability display is a follow-up. The roster signals unavailable board attention through `board_unavailable`.
- Takk’s raw receipt and Decide history show task-archive-closed actions as done. Argus surfaces show dropped. A `dropped` action transition is a Takk follow-up.

- The remote TUI (`--remote`) still has no board, as today. That gap is pre-existing and stays a named follow-up.
- Argus does not use Takk's Claude Code plugin, board mod, band or wake-on-idle. It keeps its own Hera doorbell.
- Generic Takk features with no Argus surface today (custom kinds authored by users, board creation by agents, Takk MCP tools for Argus agents) are not exposed through Argus.
- Dropping the legacy SQLite board tables after migration verification.
- Bumping the pinned Takk module from v0.6.0 to v0.7.0.
- Multi-user or off-machine Takk hosting.
- Decide proxying to a non-loopback Takk URL. Standalone Takk on the same machine can serve Decide after its administrator configures Argus's browser origins.

## Impact

- `go.mod` gains `github.com/argus-foundry/takk`.
- `internal/db` board files are replaced by a new `internal/board` adapter. The callers in `internal/mcp`, `internal/api`, `internal/daemon`, `internal/hera`, `internal/tui`, `internal/bouncerecovery` and `cmd/argus` switch to the adapter.
- `/decide` is proxied to Takk through the loopback listener. `SW_VERSION` is bumped.
- The daemon owns a new loopback listener (default `127.0.0.1:7745`) and `~/.argus/takk/`.
- Deploying requires restarting the daemon. The supervisor spawn surface is unaffected.
