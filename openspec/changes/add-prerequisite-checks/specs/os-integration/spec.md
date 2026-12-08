## MODIFIED Requirements

### Requirement: Plist content contract

The rendered LaunchAgent plist SHALL be well-formed XML that instructs launchd to run the daemon at load, restart it only on unclean exit, and execute it with a PATH computed at install time. The computed PATH SHALL contain, in this order and with duplicates removed (first occurrence kept): the directories of the resolved binaries for every configured backend, git and gh; then the entries of the user's login-shell PATH; then the fixed directories `<home>/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `/usr/bin`, `/bin`, `/usr/sbin`, `/sbin`. When the login-shell PATH cannot be captured within 3 seconds, it SHALL be omitted and the remaining parts used. All path and user-supplied values SHALL be XML-escaped so special characters cannot produce a malformed plist.

#### Scenario: Plist declares the daemon launch program

- **WHEN** the plist is rendered for a given daemon executable path
- **THEN** it SHALL declare the canonical job label and program arguments that invoke the executable with `daemon` and `start`

#### Scenario: Plist enables run-at-load and crash-only restart

- **WHEN** the plist is rendered
- **THEN** it SHALL set run-at-load to true and configure keep-alive to restart only on unsuccessful exit (so a clean daemon stop is honored)

#### Scenario: PATH includes resolved backend directories first

- **WHEN** the plist is rendered for home `/Users/me`, with `claude` resolved at `/Users/me/.npm-global/bin/claude` and a login-shell PATH of `/Users/me/.bun/bin:/usr/bin`
- **THEN** the PATH value SHALL begin `/Users/me/.npm-global/bin:/Users/me/.bun/bin:/usr/bin:` and SHALL end with the fixed directories not already present

#### Scenario: Shell capture failure falls back

- **WHEN** the login shell does not return within 3 seconds
- **THEN** the PATH SHALL consist of the resolved binary directories followed by the fixed directories

#### Scenario: Special characters are XML-escaped

- **WHEN** the plist is rendered with paths or home values containing `<`, `>`, `&`, or `"`
- **THEN** those characters SHALL appear escaped and the resulting document SHALL parse as well-formed XML
