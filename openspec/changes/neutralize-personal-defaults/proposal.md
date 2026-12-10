## Why

Several built-in defaults are tuned to one person, and a new user would inherit them:

- The board labels the human "Aaron" (`BoardConfig.HumanName` in `internal/config/config.go` `DefaultConfig`).
- The knowledge-base vault defaults to an iCloud Obsidian vault named `Metis` (`DefaultMetisVaultPath`).
- The launchd job label is `com.drn.argus.daemon` (`internal/launchagent/launchagent.go`, and `BoardRestartCommand` in `internal/config/board.go`).
- The `pi` backend pins model `gpt-sol-6.1`.
- The `codex` backend maps `OPENAI_API_KEY` from a personal secret name, `HERA_OPENAI`.

Onboarding (`add-argus-init`) asks for these values, but the defaults must be neutral first so that a user who skips a step still gets sensible values.

## What Changes

- **BREAKING** `board.human_name` defaults to empty, which means "derive". The value is resolved at daemon start-up from the macOS account full name (`id -F`), then git `user.name`, then the literal `You`.
- **BREAKING** `kb.metis_vault_path` defaults to empty. No vault is assumed; existing Obsidian/iCloud vault discovery still offers candidates in Settings and the wizard.
- **BREAKING** The launchd label becomes `io.github.argus-foundry.argus.daemon`. `argus daemon install` first boots out and deletes a legacy `com.drn.argus.daemon` job and plist if present. `BoardRestartCommand` derives from the label constant.
- **BREAKING** The `pi` default carries no model, so pi's own default applies. The `codex` default carries no `env_vars` mapping.
- Aaron's current values move into his own `~/.argus/config.toml`. A one-off migration note in the PR lists the exact keys.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `config-management`: the default configuration's board identity, pi model and codex env mapping; the default vault path becomes empty.
- `os-integration`: the plist label and path, plus legacy-label migration on install.

## Impact

- `internal/config/config.go`, `internal/config/board.go`, `internal/launchagent`, `internal/daemon/board.go` (name resolution), tests and fixtures that assert the old values (`internal/board/boardtest/stores.go` keeps "Aaron" as test data only).
- External: iris's `.iris.toml` for argus names the launchd label (memory: argus-iris-dogfood-config). Named follow-up `iris-launchd-label`: update it in the same release window.
- Frontend parity: no new surfaces; values flow through existing Settings and REST.
