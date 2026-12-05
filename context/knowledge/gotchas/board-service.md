## Board service

- **Merge and tag the Takk release before bumping Argus.** Run `make takk-bump VERSION=vX.Y.Z`, verify the pin with `go list -m github.com/argus-foundry/takk`, and review the `go.mod` and `go.sum` diff. Keep temporary `replace` directives out of the commit.

- **Verify both the embedded assets and the upgrade path on a disposable store.** Run `go test ./internal/daemon -run TestEmbeddedBoardLifecycle` to check the embedded Decide page and JavaScript and exercise bootstrap, writes and restart. For a release with asset changes, compare the assets served by the new binary with the tagged Takk sources. For schema changes, seed a temporary store using the previous tag, open that same store with the new build, and verify that the seeded boards and items are readable through the Takk client. Run `make pre-pr` before pushing.

- **The daemon singleton owns the embedded listener and store.** Argus binds IPv4 loopback, publishes the actual bound address after bootstrap, and drains HTTP before closing Takk and releasing the singleton lock. Fresh embedded startup creates no boards or items and skips standalone installation, puma-dev and onboarding. An independent `takk serve` uses its own data directory and port. An external `[board] url` disables local hosting.

- **An external Decide listener must be on loopback.** Put Argus's browser-facing origins in standalone Takk's `trusted_origins` and enable `trust_forwarded_headers` for Tailscale Serve. These are Takk startup settings.

- **Reuse `argus.token` across starts and keep it at mode 0600.** Takk validates the saved administrator token on bootstrap. The endpoint document only carries the listener URL and human identity. Read them through `internal/board/takkconn`, and keep the administrator credential out of logs, browser sessions and URLs.

- **Promotion updates an existing Takk board's external key.** The standalone and team prefixes share the same Argus role ID. Discover both prefixes before creating a board so promotion and restarts preserve item IDs, receipts and draft targets.

- **Assign every Argus item to `argus`, and persist bridge mail before acknowledging its notice.** Takk sends feedback to the assignee's integration inbox. Persist a whole batch with one unique notice ID in the local outbox transaction, then acknowledge it. On replay, skip rendering once the ID already exists because open items may have changed.

- **Use the board's current preset versions for imports.** Takk keeps existing pins on their original transition definitions. Importing Argus decisions, FYIs or todos onto older preset versions can lose dismissal or completion actions even when the stored values match.

- **A shared Takk inbox can fill its first page with notices for other boards.** Query Argus boards directly when that happens and leave foreign notices unacknowledged. Keep transport failures pending. Store a short board pointer if permanent feedback data makes the original summary impossible to render.

- **Board mappings created by another process become visible after the two-second cache expires.** Board discovery never holds the cache lock across HTTP. If both keys have open or deferred items, return board unavailable and leave both visible. Otherwise keep the board with open items, then prefer the board with history and use the lowest ID to break ties.

- **Keep SQLite writers stopped for the one-time Takk cutover.** The daemon allows up to five minutes for migration before accepting daemon RPCs, MCP, or REST traffic. It verifies the source digest in the success-marker transaction and checks for legacy writes on later starts.

- **Persist the migration's kind versions before sending the first batch.** Takk fingerprints the item and all its receipts together. An upgrade can change the current preset version, and the full item envelope must fit under Takk's 2 MiB import cap.

- **The archive guard reads Takk open counts before taking the Argus write lock.** Include deferred decisions, actions, todos and Tasks. Forced archive can commit while Takk is down. Commit FYI forwarding, solo-board closure and handoff posts to the local board outbox with the lifecycle transaction, then retry through the adapter. Match forwarded FYIs by exact body suffix before resolving the source.

- **Resident approval rows are authoritative.** A request posts its Takk decision before registering the grant locally. A decision commits the grant state, local Hera notice and close job before contacting Takk. Ordinary board answers, dismissals and authored edits must check the local approval projection.

- **Read rail attention from the adapter cache.** Refresh external changes from Takk's event cursor on the notification tick. A matching receipt and Takk notice represent one board change, even though the notice still needs to be saved to Hera mail.

- **Keep exact dismissal notes through the Argus API.** SQLite accepted NUL bytes in dismissal notes. Takk rejects them in response text, so an opaque transport marker references the original Argus note for those responses.

- **Purging a solo task cascades through its legacy board ownership foreign keys.** The purge queues a Takk hide and can change the source digest. A restart verifies retained source rows by import fingerprint and keeps previously verified history whose source owner was purged.

- **The Takk action preset only supports a done receipt.** Argus projects task-archive closure as dropped. Takk’s raw receipt and Decide history show done until the action preset supports a dropped transition.

- **Takk network calls run off the local pane delivery tick.** Board jobs, remote notices and attention have independent request budgets. A bridge or Hera roster response uses `board_unavailable` when its board attention read fails and preserves its other data.

- **Read Takk's event head before loading a full TUI snapshot.** Advance the cursor only after the affected board snapshots load, so an event arriving during the read is available on the next poll. Each changed batch uses one cross-board counts request and each HTTP request has its own deadline.

- **Keep closed-only boards, with separate queries for the eight recent human outcomes and all finished Tasks.** Use Takk's recent-terminal order to limit human history at the service. Count finished Tasks independently before deciding which queries the board needs.

- **Keep the finished projection when an item closes between the open and finished requests.** The event may still arrive on the next poll. An equal snapshot should keep its revision.

- **TUI mutations wake the cursor poll.** A successful mutation can already be visible through the Store's event stream before its status callback runs. An unchanged projection keeps the same revision and skips another rail rebuild.

- **Scope Decide tickets from the rail snapshot after syncing navigation.** Takk membership can include hidden and historical boards. Build the ticket's explicit scope from visible Argus roles, translated to Takk board IDs, and validate a focused item against its selected board. The resident team's board is outside the ordinary Hera rail.

- **Refresh existing boards before forwarding a ticket exchange or browser-session request.** Takk's hidden-board check uses the published metadata. Serialize the Argus rail read and publication with ticket minting so an older snapshot cannot reopen an archived board. Only ticket minting provisions empty boards.

- **Read Decide's SQLite change fingerprint from a dedicated observer connection.** A writer's own `PRAGMA data_version` misses its writes. Coalesce concurrent refreshes and sample before reading navigation. After a publication error, discard the cached snapshot because the failing attempt may have updated only some boards.

- **A request already in flight when an archive commits can finish against the prior metadata.** The next request observes the committed archive before it can reach Takk.

- **Remove the old `[board] backend` key when editing config.** Argus ignores it and logs a warning once per config loader. Verify cutover using the `board_migration` marker in `data.sql` and `rg -F '[board] migration verified' "$HOME/.argus/daemon.log"`. Keep the source tables until the later cleanup.

- **Roll back with the previous Argus build and the pre-cutover `data.sql` backup.** Board writes made after cutover live only in Takk and will be missing from the restored SQLite board.
- **Every new Takk Decide page asset needs a line in `takkDecideRoute`, and a bump can add one silently.** The proxy is a fixed allowlist, so an unlisted asset 404s in the browser while Takk's own tests pass. `TestTakkDecidePageLoadsThroughProxy` loads the real embedded page and fetches every `/decide/...` asset it references; run it after each `make takk-bump`. v0.7.0 added `theme.js`, `themes.css` and `custom-themes.css`; v0.8.0 added the Settings page (`/settings`, `/settings/settings.js|css`, `GET|PATCH /api/v1/settings`), allowed here. `DELETE /api/v1/settings/themes/*` stays closed because embedded Argus has no theme installer. The same test now loads `/settings` and its assets, so a new Settings asset fails there too.
- **`[board] theme` is only the initial theme.** Takk's own `<DataDir>/config.toml` (`~/.argus/takk/config.toml`) wins once it holds a `theme` key, and an unknown value silently falls back to Prism. Change an already-saved theme on the board's Settings page (it writes that file); editing `[board] theme` afterwards does nothing.
- **The default board port is 7746, not 7745.** Plannotator's daemon holds `127.0.0.1:7745` on the author's Mac, so the embedded listener could never start there. An explicit `[board] port` (including 7745) still works; `scripts/deploy-takk-board.sh` mirrors the default.
- **Takk owns its settings; Argus adds exactly one field, the port.** The embedded `SettingsPage` is enabled with owner `argus-human` (the principal Argus mints Decide sessions for; a different owner makes every settings call 403). The port is a `host.port` host field: stored in kv `board.port`, read by `db.Config()` below `config.toml [board] port` (which locks the field via `unavailable`), validated 1024-65535 and distinct from the REST and MCP ports. It is persisted only; the listener never moves, the page shows `restart_pending`, and Argus never restarts the daemon. Host keys must start with `host.` or Takk's settings read errors.
- **Takk owns the display name too (v0.8.1+).** While `SettingsPage` is set, `Bootstrap` keeps a name saved on the Settings page and ignores `BootstrapOptions.HumanName`, so Argus can keep passing `[board] human_name` at every start as the seed. Do not mirror or store the name in Argus; read it from Takk (the human session's `display_name`). Pinning v0.8.0 would let every restart overwrite the saved name. `TestBoardDisplayNameSurvivesRestart` guards this.
- **Settings page tests need an owner browser session.** A bearer token cannot read `/api/v1/settings`; mint a Decide ticket for the human principal, exchange it with a cookie jar, then use `WithCSRF`. See `TestEmbeddedBoardSettingsPage`. `boardtest` Takk fixtures enable the page so proxy tests hit real routes.
- **Never tell the user to run `argus daemon restart` for the launchd daemon.** That command stops the daemon and then runs it in the FOREGROUND of the calling terminal; launchd will not respawn it (graceful stop exits 0, KeepAlive is `SuccessfulExit=false`), so the daemon ends up tied to that terminal. Restart notices use `config.BoardRestartCommand` (`launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon`, the same as `scripts/deploy-takk-board.sh`).
- **`[board] enabled = false` is a distinct state, not an outage.** `board.ErrBoardDisabled` wraps `ErrBoardUnavailable` so every existing degrade path still works, but consumers that can say more (REST `board_disabled`, MCP text, TUI/web wording) must test `ErrBoardDisabled` FIRST, and must not set `board_unavailable`/outage markers for it. `unavailable()`/`boardUnavailable()` return the sentinel unwrapped and unlogged, or a disabled board would log on every call.
- **A disabled board must idle every loop, not just fail quietly.** Skip a disabled store (`board.IsDisabled`) in `board.WatchNotices`, the daemon's Hera notice delivery tick and `pollBoardTaskEvidence`; the TUI must not start the Takk feed at all (`OpenTUI` would reread the migration marker every second forever). The daemon skips the listener AND the migration, so no `~/.argus/takk` and no `board_migration` row exist; `enabled = false` also beats `[board] url` (the Takk proxy gets an empty endpoint).
- **`BoardConfig.Enabled` is a `*bool`; only call `BoardEnabled()`.** A bare `BoardConfig{}` (tests, helpers) must mean "on". The REST middleware handles disabled before any routing, so a new board route needs no per-handler disabled check as long as its path matches `nativeBoardRoute`, `/decide`, `/settings` or `/api/v1`.
