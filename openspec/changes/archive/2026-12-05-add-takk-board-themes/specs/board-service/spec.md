## MODIFIED Requirements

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

## ADDED Requirements

### Requirement: Board theme

The daemon SHALL pass `[board] theme` to the embedded Takk as its initial web theme. A theme saved by Takk in its data directory takes precedence, and an empty or unknown value leaves Takk's default.

#### Scenario: Configured initial theme

- **WHEN** `[board] theme = "ink"` is set and Takk has no saved theme
- **THEN** the served Decide page carries the `ink` theme

#### Scenario: Saved theme wins

- **WHEN** Takk's data directory already holds a saved theme
- **THEN** the configured value does not override it
