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

