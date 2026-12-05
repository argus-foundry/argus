## ADDED Requirements

### Requirement: Usage readouts show Claude account health

`GET /api/usage` SHALL include, for each Claude account whose health is not `ok`:

- `health`: `signed_out` or `unreadable`;
- `health_since`: an RFC 3339 timestamp;
- `config_dir`: the account's Claude config directory (`~/.claude` for the default account), for `signed_out` only.

`health`, `health_since` and `config_dir` SHALL be omitted for a healthy account. TUI Usage Limits and web Settings SHALL show, under that account:

- for `signed_out`: "Signed out — run /login", with the account's Claude config directory;
- for `unreadable`: "Usage unreadable since <local time>".

Reading health SHALL NOT start probes or sign-in lookups. The macOS app is a named follow-up (`macos-account-health`).

#### Scenario: Signed-out account in TUI Settings

- **WHEN** the daemon reports account `personal` as `signed_out`
- **THEN** Usage Limits shows "Signed out — run /login" under `personal` with its config directory

#### Scenario: Healthy account shows no health line

- **WHEN** an account's health is `ok`
- **THEN** the usage snapshot omits `health` and neither TUI nor web shows a health line for it

#### Scenario: Unreadable account in web Settings

- **WHEN** the daemon reports account `personal` as `unreadable` since 07:12 local time
- **THEN** web Settings shows "Usage unreadable since 7:12 AM" under `personal`

### Requirement: Usage readouts show duplicate-identity accounts

`GET /api/usage` SHALL report a duplicate account as follows:

- `health`: `duplicate`;
- `duplicate_of`: the account it duplicates;
- `health_since`: when the duplicate was first seen;
- `config_dir`: its Claude config directory.

TUI Usage Limits and web Settings SHALL show: "Same Claude login as <account> — run /login (CLAUDE_CONFIG_DIR=<dir> claude) with the right account".

#### Scenario: Duplicate account in Settings

- **WHEN** the daemon reports `personal` as `duplicate` of `default`
- **THEN** TUI and web Settings show "Same Claude login as default" under `personal` with its config directory
