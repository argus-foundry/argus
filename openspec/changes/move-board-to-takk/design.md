## Context

The draft design in PR #1303 (`extract-board-service`) proposed a separately deployed board service ("Delphi") with Argus as a REST client in phases P2–P3. That service now exists as Takk (`argus-foundry/takk`, module `github.com/argus-foundry/takk`). This change is the P2–P3 cutover. It replaces the Delphi naming and the separately-run-service assumption with the decisions below, and keeps #1303's facade, notice and archive ideas where they still fit.

At the start of this change Takk had everything under `internal/`, no release tags, no board nesting metadata, no history import, per-board-only counts, inbox and events, a Decide page that only trusts `localhost`-style hosts, and a Decide port that predates several Argus Decide features. Argus's board is about 11,200 lines of Go across `internal/db`, `internal/api`, `internal/mcp`, `internal/hera`, `internal/daemon` and `internal/tui`, plus `decide.html` (1,848 lines).

## Goals

- Inside Argus everything works exactly as it does now, with Takk underneath.
- Argus uses only Takk's public API: its exported Go packages and REST. It never reads or writes Takk's tables.
- No loss of Aaron's board history.

## Decisions

### D1. Pin Takk as a Go module

`go.mod` requires `github.com/argus-foundry/takk vX.Y.Z`. Takk cuts semver tags on `main`, starting at `v0.1.0`. Argus picks up Takk only by bumping the pin: `make takk-bump VERSION=vX.Y.Z` runs `go get github.com/argus-foundry/takk@VERSION && go mod tidy`, and the procedure (with how to verify that the embedded Decide assets and schema migrations moved) lives in `context/knowledge/gotchas/board-service.md`. While a Takk change and its Argus consumer are being developed together, a temporary `replace` directive is never committed. The Takk PR is merged and tagged first.

### D2. Host Takk in-process on its own loopback listener

The daemon builds Takk from the pinned module with Takk's exported embed constructor (data dir `~/.argus/takk/`, listener `127.0.0.1:7745` by default, `[board] port` to change it) and serves it on a dedicated `http.Server`. Rejected: a supervised child process built from the same pin.

- **Why in-process:** the pin compiles Takk into the `argus` binary, so Argus and Takk can never drift in version. There is no second binary to build, sign (the TCC/Keychain re-prompt problem in `gotchas/sandbox.md`), install, find on `PATH` or supervise. A daemon bounce restarts Takk with it. The board is daemon-owned coordination state, and the supervisor's agent PTYs are unaffected.
- **Cost:** a Takk panic could take the daemon down. Takk's handler is wrapped in a recovering middleware, and Takk's own `serve` lock is not used for the embedded instance, so a standalone `takk serve` on port 7337 with its own data dir can run alongside.
- **Same code path either way:** Argus still talks to the embedded server over loopback HTTP through Takk's exported Go client, never by calling Takk's service types directly. Pointing Argus at an external server is then a config change only: `[board] url` and `token_file`. When `url` is set the daemon skips hosting.

### D3. Credentials

On first start the daemon creates an administrator principal and token through Takk's exported embed bootstrap. It writes the token to `~/.argus/takk/argus.token` (0600) and the endpoint to `~/.argus/takk/endpoint.json`. It also registers one human principal (display name from `[board] human_name`, default `Aaron`) that Decide sessions and relayed human actions act as. The token never leaves the machine. It is never sent to a browser or put in a URL.

### D4. One Takk board per Argus coordinator role

Each coordinator role that owns a board maps to one Takk board, created on first use. Team and sub-coordinator boards use external key `argus:role:<role_id>`. Standalone task boards use `argus:task:<role_id>` so Decide groups them separately. Promotion changes the existing board's key and preserves its board and item IDs. Argus keeps role identity, visibility and the solo `@task-board/` orchestrator rows. Argus syncs each board's title, `parent_board_id`, `sort_order` and hidden flag from the rail's canonical navigation (`heramodel.BoardNavigation`) before minting a Decide link and on the notify tick when navigation changes. Item IDs are global in both systems and are preserved by the migration (D8). A role-to-board cache is rebuilt from Takk by external key.

### D5. One adapter, same method set

`internal/board` defines the board operations that Argus callers use today (post, update, list, read, answer, FYI actions, defer, read state, dismiss, resolve, open counts, unread, Task evidence, task boards) and implements them over Takk's Go client. Argus-only rules move into it as pure functions: Task state validation and `ready_to_release` gating, attention and quiet rules, summary text rendering, and `scope=task` handling. The `internal/db` board methods are removed once every caller uses the adapter. The TUI process uses the same adapter against the daemon-hosted endpoint from `endpoint.json`. It already reads `~/.argus/data.sql` directly in local mode, and the Hera model build that reads boards already runs off the UI thread.

This departs from routing TUI reads through the daemon's board REST routes. Those routes return one board at a time, while the rail model needs every board's counts on each rebuild, which Takk's cross-board counts call answers in one request. The remote TUI keeps its existing no-board gap.

The local TUI polls Takk's cross-board event cursor off the UI goroutine. A full snapshot starts from the current event head. A changed cursor refreshes the cross-board counts once and reloads only affected boards. Requests have independent deadlines. Each board fetch includes open and deferred items, eight recent finished non-Task items, and all finished Tasks. The published snapshot is shared by the rail, board panes and jump switcher, and its revision participates in the rail rebuild gate alongside SQLite's data version. Failed snapshots display board unavailable and retry without replacing the rest of the Hera model.

### D6. Argus-specific kinds

Takk's presets cover decision, FYI, action and todo, including structured options with `recommended` and `reason`, free-text decisions, `blocking`, `command`, `trigger` and `trigger_pending`. Argus publishes one custom kind, `argus/task`, at startup. Its integration-only fields match Decide's contract: `state`, `effective_state`, `blocker` (`kind` and `detail`), `work_link`, `pr_url`, `allow_no_ci`, `evidence` (Argus PR evidence keys), and optional `evidence_summary` and `ready_to_release`. Argus assigns each posted item to its administrator principal `argus` so the integration inbox receives human-response notices. The human and the coordinator resolve Tasks as done or dropped, and dropped requires a note. Evidence polling, expiry and the PR poller stay in the Argus daemon, which writes evidence with revision-guarded updates.

### D7. Notices and the `Aaron (board)` message

Takk writes one notice per accepted response batch. The daemon reads the all-boards integration inbox on a ticker independent of local pane delivery and queries Argus boards directly if foreign notices fill the first page. It leaves foreign notices available to their consumer. For each Argus notice it renders the existing summary text from the notice feedback and current board items, including the `Still open:` lines and the decision, FYI and work-item variants. Permanent feedback errors produce a short pointer to the item. The daemon commits the self-addressed `hera_messages` batch with a unique Takk notice ID before acknowledging it. A replay can acknowledge an already stored batch without creating new messages. `hera.DeliverBoardNotices` and `Service.Deliver` ring the doorbell. Argus's own notices for resident approvals, account moves, handoff settlement and system notes use the local insert path.

### D8. Migration

On the first daemon start with Takk enabled, `internal/board/migrate` reads `hera_board_items`, `hera_board_fyi_receipts` and the board-owning roles from `data.sql`. It creates the boards (D4) and imports every item through Takk's integration import API with the original item ID, kind, subject, body, structured options, answer choice and note, read, deferred, started, resolved, outcome, `resolved_by`, timestamps, Task data and evidence, plus FYI receipts. Import is keyed by source item ID and payload fingerprint: an identical re-import is a no-op and a mismatch is a hard error. After import it compares counts by board, kind and state, and writes the result to `task_meta`-style marker `board_migration` (`done` plus counts), or an error that disables board writes and shows "board unavailable" rather than an empty board. Pending and delivered `hera_messages` stay in Argus, and importing history produces no new notices. The legacy tables are left untouched for verification and rollback. The importer is tested against a copy of a seeded database, and the deploy steps tell Aaron to back up `data.sql` first.

The startup check compares the SQLite snapshot digest with the marker for the configured Takk target. A restart retries failed imports and detects writes from legacy callers or a rollback. It preserves the initially selected kind versions across retries and checks the verified digest in the transaction that records success. The importer provisions roles with historical items. The adapter creates other boards on first use. Use `argus board migrate --db <copy> --takk-dir <scratch-dir> --dry-run` to inspect the source counts, then omit `--dry-run` to verify an import and measure the largest serialized item envelope. The CLI reserves the live store for daemon startup. Keep the live backend on SQLite until stages 4.1–4.4 wire all callers through the adapter.

The verified marker records imported item IDs and their Argus owners. A task purge can cascade-delete legacy rows when it deletes a standalone board owner. The daemon commits a hide job with that purge and retains the Takk history. On a digest change, the importer accepts missing legacy rows whose verified items remain at the target, and replays retained source rows against Takk's immutable import fingerprints. It checks destination counts with preserved history and Takk-authored items included, and rejects a changed source row by item ID.

### D9. Decide through the daemon

With the Takk backend selected, the daemon serves `/decide`, its assets and the page's allowlisted Takk `/api/v1/` routes through a loopback Takk listener. The proxy strips `Authorization` and preserves the browser-facing Host for Takk's origin checks. Embedded Takk trusts Argus's loopback, Tailscale IP and MagicDNS origins for the API's startup port range, including the MagicDNS HTTPS origin for Tailscale Serve. A standalone Takk listener on loopback uses those origins from its own configuration. The decision-link routes sync board metadata from the rail, mint a human ticket scoped to the visible boards, and return a local `/decide#ticket=…` URL. A targeted URL carries Takk board and item IDs, and the session carries a same-origin return link to the Argus web app. An empty rail has no ticket scope and returns a clear error.

The SQLite backend keeps its standalone page, in-memory decision sessions and decision-events SSE until stage 8a. Argus's existing authenticated board routes, including the routes used by macOS, continue to work with both backends.

Before forwarding a ticket exchange or a cookie-authenticated board request, Argus checks a SQLite change fingerprint from a dedicated observer connection. The observer reconnects after a connection error. Concurrent requests share one refresh, and a request that observed a later change waits for a refresh that covers it. Argus publishes only changed metadata on existing boards. Archive and nuke requests through the API also schedule a refresh after committing the change. Takk checks hidden status on every request, so an earlier session loses access to a board on the next request after its owner leaves the rail and keeps access to its visible siblings. Argus reports board unavailable if publication fails or exceeds the four-second proxy budget. First-time ticket minting has 30 seconds to provision the rail.

### D10. Archive, handoff and resident approvals

- **Archive guards:** `ArchiveHeraUnit` and `childrenVerdict` read open counts by kind from Takk before the archive transaction and refuse on open decisions, actions, todos or Tasks, unless forced. A Takk error refuses the archive. It never reads as an empty board. FYI push-up re-posts open FYIs to the parent board and resolves the originals through the adapter, idempotently by the existing body marker. Solo task archive bulk-resolves the task board through the adapter.
- **Handoff:** `SettleHandoff` posts its FYI or decision through the adapter after the local transaction.
- **Resident approvals:** the `resident_approvals` table stays in Argus as the authority. Its foreign key to `hera_board_items` is dropped. The approval's board item lives in Takk under the same ID. Request inserts the Takk decision first and then the local row in one local transaction. Decide updates the local row first, then resolves the Takk item and retries until it succeeds.

### D11. Staged landing

Each Argus PR keeps `make pre-pr` green and is safe to merge alone. A temporary `[board] backend = "sqlite" | "takk"` switch (default `sqlite`) lets the adapter, migration and caller rewiring land in separate PRs. The final PR switches the default to `takk`, deletes the SQLite board implementation and the switch, and archives this change.

### D12. Failure behavior

If Takk is unreachable, board reads return an "unavailable" error. The TUI rail, MCP tools and REST routes show it as unavailable, never as empty, archived or successful, and non-board features keep working. Writes return an error to the caller.

## Risks

- **Latency on the rail refresh path:** a cheap SQLite read becomes loopback HTTP (see the `#1110` lesson in memory). Mitigation: one cross-board counts call per model rebuild, bounded client deadlines, and a benchmark in the TUI PR.
- **Cross-store consistency:** answer and notice are no longer one SQLite transaction. Takk's notice is durable until acked, and Argus's notice-ID key makes the handoff exactly-once.
- **Decide parity:** Takk's Decide port predates several Argus Decide changes. A Takk parity pass, checked against the `board-decision-page` spec, must land before the proxy switch.
- **Migration:** idempotent, verified by counts, legacy tables kept, and backup in the deploy steps.

## Rollback

Before the final PR, set `[board] backend = "sqlite"` and restart the daemon. Legacy tables are untouched until a later cleanup, but board writes made in Takk after cutover would not be in them. After the final PR, roll back by reinstalling the previous Argus build. The deploy Action spells this out.
