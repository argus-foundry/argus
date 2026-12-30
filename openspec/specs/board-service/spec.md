# board-service Specification

## Purpose
TBD - created by archiving change move-board-to-takk. Update Purpose after archive.
## Requirements
### Requirement: Takk is the board store

Argus SHALL store all coordinator and standalone task board items, answers, receipts and attention state in Takk. Argus SHALL access Takk only through Takk's exported Go packages and its REST API, never through Takk's database. Authenticated board behavior specified by `coordinator-board`, `board-decision-page`, `resident-approvals`, `hera-auto-archive`, `rest-api`, `mcp-server`, `hera-view` and `macos-app` SHALL behave the same with Takk as the store, including MCP tool names, arguments and results, native-client REST paths and response shapes, item IDs, summary message text and attention counts.

#### Scenario: MCP parity

- **WHEN** a coordinator calls `hera_board_post`, `hera_board_update`, `hera_board_list` or `hera_board_resolve` with the same arguments as before the cutover
- **THEN** the result has the same shape and meaning, and the item is stored in Takk

#### Scenario: No direct database access

- **WHEN** the Argus source is searched for Takk table names or opens of Takk's SQLite file
- **THEN** there are none outside Takk's own module

#### Scenario: Saved rollout setting

- **WHEN** an existing config.toml contains `[board] backend`
- **THEN** Argus ignores the obsolete key, warns once and loads the remaining configuration

### Requirement: Pinned Takk version

Argus SHALL depend on Takk as a Go module pinned to a semver release tag in `go.mod`, with no committed `replace` directive. Argus SHALL pick up Takk changes only by changing that pin, and SHALL provide a documented bump procedure.

#### Scenario: Bump

- **WHEN** a maintainer runs the documented bump with a new Takk tag
- **THEN** `go.mod` and `go.sum` change to that tag and `make pre-pr` verifies the build

### Requirement: Daemon-hosted service

The Argus daemon SHALL host Takk in-process from the pinned module on a dedicated loopback listener (default `127.0.0.1:7746`, configurable), with its data under `~/.argus/takk/`. The daemon SHALL create and store its own Takk administrator credential with owner-only permissions and SHALL never send it to a browser or put it in a URL. When `[board] url` is configured, the daemon SHALL use that external Takk server instead of hosting one.

#### Scenario: First start

- **WHEN** the daemon starts with no `~/.argus/takk/` directory
- **THEN** it creates the directory, starts Takk on the loopback listener, writes the credential file with mode 0600 and the endpoint file, and board operations succeed. The new embedded store contains no demo boards or items

#### Scenario: External server

- **WHEN** `[board] url` and `token_file` are set
- **THEN** the daemon starts no embedded Takk and all board operations use the external server

#### Scenario: Default port

- **WHEN** no `[board] port` is configured
- **THEN** the embedded listener binds `127.0.0.1:7746`, and an explicit `[board] port` still overrides it

### Requirement: Board identity mapping

Each Argus coordinator role that owns a board SHALL map to exactly one Takk board keyed by its role ID. Team and sub-coordinator boards SHALL use `argus:role:<role_id>`, and standalone task boards SHALL use `argus:task:<role_id>`. Argus SHALL keep that board's title, parent board, order and visibility in step with the Hera rail's canonical board navigation. Promoting a task board SHALL update the same board and preserve its item IDs.

#### Scenario: Nested sub-coordinator

- **WHEN** a visible coordinator has a visible sub-coordinator with board items
- **THEN** the sub-coordinator's Takk board names the coordinator's board as its parent, in rail order

#### Scenario: Task board promotion

- **WHEN** Argus promotes a standalone task board to a team
- **THEN** its Takk board external key changes to the team prefix and the board and item IDs remain stable

### Requirement: Board notices use the Hera doorbell

When the human responds to board items, Argus SHALL persist one batch of self-addressed Hera messages per resulting Takk notice with the existing `Aaron (board)` summary text. Argus SHALL acknowledge the Takk notice only after storing the batch. If permanent feedback data prevents rendering the original summary, the batch SHALL contain a short pointer to the board item. Delivery to the coordinator SHALL use the existing Hera doorbell. Argus SHALL NOT use Takk's Claude plugin or wake-on-idle.

#### Scenario: Crash between store and ack

- **WHEN** the daemon stores a batch of self-addressed Hera messages for a notice and stops before acknowledging it
- **THEN** after restart the notice is seen again, no second batch is created, and the notice is acknowledged

#### Scenario: Shared endpoint inbox

- **WHEN** foreign notices fill the all-boards inbox page before an Argus notice
- **THEN** Argus retrieves and stores its notice through the board inbox and leaves the foreign notices available to their consumer

### Requirement: One-time board migration

On the first daemon start after cutover, Argus SHALL import all existing board data from its SQLite database into Takk, preserving item IDs, kinds, content, structured options, answers, read, deferred, started and resolved state, outcomes, resolvers, timestamps, Task data and evidence, work metadata, and FYI receipts. The import SHALL be idempotent, SHALL verify counts by board, kind and state, SHALL produce no new notices, and SHALL leave the legacy tables unchanged. A failed or mismatched import SHALL make the board report unavailable instead of empty. The migration SHALL require a target whose items, if any, match a prior import of the same source.

#### Scenario: Re-run

- **WHEN** the migration runs again after a successful import
- **THEN** it changes nothing and reports the same counts

#### Scenario: Verified migration is visible in the daemon log

- **WHEN** the daemon completes the import and persists the verified marker
- **THEN** it logs the migration target and counts in `daemon.log`

#### Scenario: Mismatch

- **WHEN** an item already in Takk differs from the legacy row with the same ID
- **THEN** the migration stops with an error naming the item, and board surfaces report unavailable

#### Scenario: Rehearse from an offline database copy

- **WHEN** the operator runs `argus board migrate` with an offline database copy and a scratch Takk directory
- **THEN** the CLI prints per-board counts by kind and state, and dry-run mode reads only the source
- **AND** the CLI refuses the live Takk directory

#### Scenario: Legacy history changes after a verified import

- **WHEN** the daemon starts and the SQLite board snapshot differs from the verified marker
- **THEN** the daemon retries the import using the recorded kind versions and writes a new success marker only while the verified source snapshot still matches
- **AND** a changed legacy item that conflicts with its imported ID makes the board unavailable

#### Scenario: Purged board history on restart

- **WHEN** a standalone task is purged after its SQLite board has been verified in Takk
- **THEN** Argus hides the Takk board and retains its items and receipts
- **AND** the next migration run accepts the missing source rows when their previously verified Takk items still exist
- **AND** it verifies remaining source fingerprints, imports any new legacy rows, and rejects a changed legacy row by item ID

### Requirement: Decide through Argus

The Argus daemon SHALL serve `/decide` from Takk's Decide page by proxying to its embedded listener or a configured loopback Takk URL, so the existing decision-link flow, Tailscale access and mobile use keep working. The proxy SHALL forward only the routes the page needs, SHALL strip `Authorization` headers, and SHALL rely on Takk's scoped human session for authorization. Decide links SHALL cover the boards visible on the Hera rail and SHALL carry a return link to the Argus web app.

The Argus board REST endpoints SHALL return `Cache-Control: no-store`, including on authorization failures.

#### Scenario: Native board responses are private

- **WHEN** a client requests a role board or aggregate board endpoint
- **THEN** its response carries `Cache-Control: no-store` whether the request succeeds or authentication fails

#### Scenario: Bearer token through the proxy

- **WHEN** a request to a proxied route carries an `Authorization` header
- **THEN** the header is removed before forwarding and the request is authorized only by its human session cookie

#### Scenario: Open a focused item through Argus

- **WHEN** an authenticated client requests a decision link for an item on a visible board
- **THEN** the link selects that board and item, including a finished item
- **AND** the browser session can access only the boards visible on the rail at launch

#### Scenario: A board leaves the rail during a review session

- **WHEN** a board becomes hidden or archived after a browser has exchanged a ticket
- **THEN** the next proxied board request reflects current rail visibility
- **AND** Takk denies reads and responses on that board while the session still works for its visible sibling boards

#### Scenario: Non-loopback Takk endpoint

- **WHEN** Argus is configured with a Takk URL outside loopback
- **THEN** Decide reports that it requires a loopback Takk server

### Requirement: Board unavailability

If Takk cannot be reached or returns an error, every board surface SHALL report the board as unavailable and SHALL NOT present an empty, successful or archivable state. An archive guarded by open board items SHALL be refused while the board is unavailable, unless forced. Non-board Argus features SHALL keep working. Coordinator roles in the Hera roster and bridge snapshots SHALL expose `board_unavailable` when they cannot read board attention.

#### Scenario: Local TUI sees an external board change or outage

- **WHEN** a Takk board changes without a corresponding SQLite write
- **THEN** the TUI refreshes its unread attention, board panes and jump candidates from the same bounded background snapshot
- **AND** unchanged polls skip the rail rebuild
- **AND** failed reads show board unavailable while local task and session navigation remains usable

#### Scenario: Archive while unavailable

- **WHEN** a sub-coordinator archive is requested and Takk is unreachable
- **THEN** the archive is refused with a board-unavailable error

### Requirement: Board theme

The daemon SHALL pass `[board] theme` to the embedded Takk as its initial web theme. A theme saved by Takk in its data directory takes precedence, and an empty or unknown value leaves Takk's default.

#### Scenario: Configured initial theme

- **WHEN** `[board] theme = "ink"` is set and Takk has no saved theme
- **THEN** the served Decide page carries the `ink` theme

#### Scenario: Saved theme wins

- **WHEN** Takk's data directory already holds a saved theme
- **THEN** the configured value does not override it

### Requirement: Takk owns board settings

The daemon SHALL NOT mirror, override or reconcile Takk-owned settings (theme, display name and any other setting Takk's Settings page stores in its data directory). `[board] theme` SHALL remain only the initial default and a theme saved by Takk SHALL win. The one setting Argus owns is the board listener port.

#### Scenario: Saved display name survives a daemon restart

- **WHEN** the owner saves a Display name on Takk's Settings page and the daemon restarts with `[board] human_name` set
- **THEN** the board keeps the saved name and `[board] human_name` only seeds a board that has none

#### Scenario: Takk-saved theme persists across restarts

- **WHEN** the user selects a theme on Takk's Settings page and the daemon restarts
- **THEN** the board keeps that theme regardless of `[board] theme`

### Requirement: Embedded board Settings page

When the daemon hosts the embedded Takk, it SHALL enable Takk's Settings page with the human principal `argus-human` as owner. When `[board] url` selects an external board, it SHALL enable no page.

#### Scenario: Gear link appears in the embedded Decide page

- **WHEN** the embedded Takk serves the Decide page through Argus
- **THEN** the page includes its Settings gear link and `/settings` loads for a Decide session

#### Scenario: External board enables no page

- **WHEN** `[board] url` is set
- **THEN** the daemon enables no embedded Settings page

### Requirement: Board port is a restart-required host setting

The effective board port SHALL be `config.toml [board] port` if defined, else the Settings kv value `board.port`, else the default. The port SHALL appear on Takk's Settings page as a host-supplied field: validated to 1024 to 65535 and different from the REST and MCP ports, reported `unavailable` with the reason when defined in `config.toml`, persisted without moving the running listener, and reported `restart_pending` with a restart message naming `launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon` (never `argus daemon restart`, which runs the daemon in the foreground and launchd will not respawn it) while it differs from the running listener's port. The daemon SHALL never restart itself for a port change.

#### Scenario: Port edit does not move the listener

- **WHEN** the owner changes the port to 7800 while the board listens on 7746
- **THEN** the listener stays on 7746 and the next view reports the port restart-pending with that restart message

#### Scenario: Invalid port rejected

- **WHEN** the owner submits port 80
- **THEN** the page shows an out-of-range error and nothing is stored

#### Scenario: config.toml-defined port is read-only

- **WHEN** `config.toml [board] port` is defined
- **THEN** the port field is reported `unavailable` and rejects updates

### Requirement: Settings routes through the Decide proxy

The Argus Decide proxy SHALL allow `GET` and `HEAD` for `/settings`, `/settings/settings.js` and `/settings/settings.css`, and `GET` and `PATCH` for `/api/v1/settings`, under the same exact-path matching, `no-store` and no-referrer headers, human-session auth and trusted-origin handling (including Tailscale) as `/decide`, and SHALL NOT allow other methods on these paths or `DELETE /api/v1/settings/themes/*`.

#### Scenario: Settings reachable over Tailscale like Decide

- **WHEN** a browser holding a Decide session opens `/settings` through the Tailscale origin
- **THEN** the page loads and its data calls pass the origin and CSRF checks

#### Scenario: Theme deletion route stays closed

- **WHEN** a client sends `DELETE /api/v1/settings/themes/foo` through Argus
- **THEN** the response is 404

### Requirement: Board off switch

`[board] enabled` in `config.toml` SHALL default to `true`. When it is `false` the daemon SHALL NOT start the embedded Takk listener, SHALL NOT run the startup migration and SHALL NOT create or touch `~/.argus/takk`, even when `[board] url` is set. The daemon SHALL log `[board] disabled in config` at startup. Non-board Argus features SHALL keep working.

#### Scenario: Disabled daemon starts no board

- **WHEN** the daemon starts with `[board] enabled = false`
- **THEN** no listener is started, no migration row is written and `~/.argus/takk` does not exist

#### Scenario: Disabled beats an external board

- **WHEN** `[board] enabled = false` and `[board] url` is set
- **THEN** the daemon connects to no board and Decide is not proxied

### Requirement: Disabled board state

A disabled board SHALL be reported as a distinct state, never as an outage. Board reads and writes SHALL fail with an error that names `[board] enabled = false` and still satisfies the board-unavailable check. MCP board tools SHALL return that error. REST board, Decide, Settings and `/api/v1` routes SHALL answer `503` with code `board_disabled` (a short explanatory page for `/decide` and `/settings`). Roster and bridge responses SHALL NOT set `board_unavailable` for a disabled board. The TUI and web SHALL show "Board disabled ([board] enabled = false)" instead of an outage or stale message, raise no unread or unavailable markers, and background board loops (notice drain, task-evidence poll, TUI feed) SHALL idle without logging per tick.

#### Scenario: MCP tool on a disabled board

- **WHEN** a coordinator calls `hera_board_list` while the board is disabled
- **THEN** the tool returns an error saying the board is disabled in config

#### Scenario: REST route on a disabled board

- **WHEN** a client calls a board route while the board is disabled
- **THEN** the response is `503` with code `board_disabled` and the explanation

#### Scenario: TUI shows disabled, not an outage

- **WHEN** the TUI runs against a config with the board disabled
- **THEN** no board feed starts, the board pane reads "Board disabled ([board] enabled = false)" and the rail shows no board-unavailable marker

### Requirement: Spawned sessions keep the standalone Takk plugin out

Argus SHALL keep the standalone Takk Claude Code plugin out of every session it spawns, because Argus's embedded board is the only board an Argus agent may use. Every Claude-family launch SHALL disable the plugin id `takk@takk` through inline settings (`enabledPlugins` set to false), merged into any inline settings Argus already passes for that launch. Every launch on every backend SHALL set `TAKK_PLUGIN_DISABLED=1` in its environment. A backend command that already carries its own `--settings` SHALL keep it, and only the environment variable applies. `[board] suppress_standalone_plugin = false` SHALL turn both off. The setting SHALL change nothing outside sessions Argus spawns.

#### Scenario: Claude launch disables the plugin

- **WHEN** Argus builds a Claude-family launch with the default configuration
- **THEN** the command carries `--settings` with `enabledPlugins` `takk@takk` set to false, and the environment contains `TAKK_PLUGIN_DISABLED=1`

#### Scenario: Any other backend gets the environment variable only

- **WHEN** Argus builds a Codex, Pi, OpenCode or custom launch
- **THEN** the environment contains `TAKK_PLUGIN_DISABLED=1` and the command carries no plugin-disable settings

#### Scenario: Resident settings merge

- **WHEN** Argus builds the resident launch, which already passes an inline `--settings` JSON
- **THEN** the command has exactly one `--settings`, holding both the resident's permission policy and the plugin disable

#### Scenario: Opt out

- **WHEN** `[board] suppress_standalone_plugin = false`
- **THEN** no plugin-disable settings and no `TAKK_PLUGIN_DISABLED` variable are added

### Requirement: Decide keeps the Tasks tab

Argus SHALL pass `embed.Options.TaskBoards` with its task kind key and task-board external-key prefix wherever it builds the embedded Takk, so Decide shows the Tasks tab and the flat Tasks board group.

#### Scenario: Tasks group present

- **WHEN** the embedded board starts
- **THEN** its options name `argus/task` as the task kind and `argus:task:` as the board key prefix

### Requirement: Task kind publishing conflict is explicit

When Takk refuses to publish Argus's task kind because the key is managed in Takk Settings, Argus SHALL log an error that names Settings > Item types and leave the board unavailable. It SHALL NOT retry in a loop or stop the daemon. A conflict meaning "version already published" SHALL remain harmless.

#### Scenario: Key created in Settings

- **WHEN** the human created a kind with key `argus/task` in Takk Settings and the daemon starts
- **THEN** the board reports unavailable with a message naming Settings > Item types and the daemon keeps running

### Requirement: New boards follow the default kind list

The embedded board's default kind list SHALL include the task kind, so a board created by Argus follows kinds the human adds in Takk Settings. Argus SHALL still grant the human board membership on every board it ensures.

#### Scenario: Human adds a kind

- **WHEN** the human adds a kind in Takk Settings and a board created after this change is read
- **THEN** the kind is on that board without Argus writing a list

### Requirement: Boards Argus pinned follow the default kind list

Argus SHALL NOT write an explicit kind list to a board it creates while the default list includes the task kind. On startup, once, Argus SHALL reset to follow the default list every Argus-created board whose explicit list is exactly the list Argus used to write (decision, fyi, action, todo and the task kind), SHALL leave any other explicit list untouched, SHALL log the counts, and SHALL record completion only when no board failed so a partial failure is retried. It SHALL skip the pass when the board is disabled or unavailable, and SHALL keep a board pinned if its default list would drop the task kind.

#### Scenario: Legacy board reset

- **WHEN** the daemon starts and a board's list equals Argus's old list
- **THEN** the board follows the default list and offers kinds the human adds in Takk Settings

#### Scenario: Pinned board left alone

- **WHEN** a board's list differs from Argus's old list
- **THEN** it is not changed

#### Scenario: Rerun

- **WHEN** the pass has completed, or is rerun after a partial failure
- **THEN** finished boards are not reset again, and the pass is a no-op once recorded

### Requirement: Takk Settings Kinds work through the Argus proxy

The Argus Decide proxy SHALL forward Takk's Settings Kinds section: the asset `/settings/settings-kinds.js` (GET, HEAD), `GET` and `POST /api/v1/settings/kinds`, and `PATCH` and `DELETE /api/v1/settings/kinds/{key}` with the key unescaped, so the human can manage kinds from the board's Settings page. Takk keeps requiring the owner's browser session.

#### Scenario: Kind routes

- **WHEN** the browser requests those routes through Argus
- **THEN** they reach Takk, and other methods or paths under `/api/v1/settings/kinds` return 404

### Requirement: Argus boards are not archivable in Takk

The embedded board SHALL NOT enable archiving of host boards, so no principal can archive an Argus role or task board and Decide offers no Remove board action for one. The Argus Decide proxy SHALL NOT forward Takk's board archive or unarchive routes. Argus board visibility SHALL remain driven by the Hera rail.

#### Scenario: Archive refused

- **WHEN** an archive of an Argus board is requested from the embedded Takk, even with the administrator credential
- **THEN** Takk refuses it and the board stays unarchived

#### Scenario: Proxy route closed

- **WHEN** a browser posts to a board's archive or unarchive route through Argus
- **THEN** Argus answers 404

### Requirement: Board edits surface their latest change

Argus SHALL expose optional `change_note` and `reopen_answered` on `hera_board_update` and send them with the authored edit to Takk. Takk SHALL validate the note and reopening eligibility. Argus SHALL enforce existing board ownership and resident approval protections. The Decide proxy SHALL serve `/decide/changes.js` under its existing asset policy and forward `GET /api/v1/items/{item}/change` under the same browser-session scope as item reads.

#### Scenario: Edit an item the human has read

- **WHEN** an authorized author materially edits a previously read item with a change note
- **THEN** Decide shows the change indicator and can retrieve the comparison and note through the Argus proxy

#### Scenario: Reopen an answered decision

- **WHEN** an authorized author materially edits an eligible human-answered decision with `reopen_answered: true`
- **THEN** the same item returns to the unread queue and Decide shows the earlier answer as stale

#### Scenario: Preserve the closed item guard

- **WHEN** an author edits a closed decision without opting in to reopen it
- **THEN** Argus rejects the edit

#### Scenario: Protect a resident approval

- **WHEN** an author attempts to reopen a resident approval through the board update tool
- **THEN** Argus rejects the edit and leaves the approval intact

#### Scenario: Limit comparison access

- **WHEN** a Decide browser session requests a comparison for an item outside its scope
- **THEN** Takk denies access through the proxy

### Requirement: Previous board versions can be redacted

`hera_board_update` SHALL accept optional `redact_previous` with a revision-checked authored edit or by itself for an existing comparison. Redaction-only requests SHALL be available for closed items and leave current item content and revision intact. Argus SHALL enforce existing board ownership and resident approval protections on tool calls. The Decide proxy SHALL forward `PATCH /api/v1/items/{item}` with the scoped review cookie and CSRF header under its existing credential policy. Takk SHALL authorize reviewer redaction and return the redacted comparison without its earlier content.

#### Scenario: Redact while editing

- **WHEN** an authorized author edits an item with `redact_previous: true`
- **THEN** Takk saves the edit and the comparison response reports redaction without returning the previous version

#### Scenario: Redact without editing closed history

- **WHEN** an authorized author sets only `redact_previous: true` on a closed item, or a scoped Decide reviewer confirms redaction of a closed item's comparison
- **THEN** the comparison reports redaction and the current item content, revision and outcome are preserved

#### Scenario: Protect the reviewer route

- **WHEN** a browser session sends an authored edit, lacks valid CSRF or targets a board outside its review scope
- **THEN** Takk rejects the PATCH through the Argus proxy

### Requirement: Rollback after a board schema upgrade

The deploy rollback SHALL restore the backed-up board store when the live store's schema version is newer than the backup's, keeping the upgraded store aside, and the backup SHALL copy the board database consistently.

#### Scenario: Keep-database rollback after an upgrade
- **WHEN** rollback keeps today's database and the board store was upgraded since the backup
- **THEN** the backed-up board store is restored and the upgraded one is renamed, not deleted
- **AND** ids already issued by the upgraded store are not issued again, so later responses still reach the agent

#### Scenario: A restore step fails
- **WHEN** rollback cannot assemble or verify the backed-up board store
- **THEN** the live store is left in place, the daemon is not started, and rollback reports failure

#### Scenario: No schema change
- **WHEN** the board store's schema version matches the backup's
- **THEN** rollback leaves the board store in place

### Requirement: Todos survive the board upgrade

Upgrading a board written by Takk v1.16.0 SHALL keep every todo, open, deferred, commented, started or closed, with its state and history. Open todos SHALL gain Send back; started and closed todos SHALL be unchanged. A resumed legacy migration SHALL NOT fail only because Takk stored an open todo at a newer kind version.

#### Scenario: Upgrade with todos in every state
- **WHEN** Argus opens a v1.16.0 board holding open, deferred, commented, started and closed todos
- **THEN** each reads back in the same state and the unstarted open ones can be sent back

#### Scenario: Resumed migration
- **WHEN** a migration pinned to the earlier todo definition is resumed
- **THEN** an open todo still verifies

