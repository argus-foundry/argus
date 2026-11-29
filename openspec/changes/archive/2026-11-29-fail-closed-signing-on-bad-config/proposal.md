## Why

When `~/.argus/config.toml` exists but is rejected (a TOML syntax error, a `[git]` validation failure, or an unreadable file), the loader drops the whole overlay and defaults apply. The default signing policy is `inherit`, so new agent sessions sign with the personal key through the 1Password SSH agent. That brings back a Touch ID prompt on every agent commit, which is exactly what `agent-key` and `unsigned` exist to stop. Today only `argus doctor` notices, and only when the broken file names `agent-key`.

## What Changes

- A present-but-rejected config.toml makes agent commit signing fail closed. New agent sessions route signing through the argus signing helper. The helper fails every `git commit` with a message that names the file and the parse or validation error, and tells the user to run `argus doctor`. Sessions never inherit the personal-key setup, and never fall back to `unsigned`.
- The rejection travels inside the loaded configuration as a runtime-only field, so every launch path (TUI in-process runner, daemon, session-supervisor) sees it through the same `db.Config()` read. No new RPC or supervisor wire field is added.
- A missing config.toml is unchanged: it is not an error, and the defaults apply.
- Everything else keeps today's "a rejected file drops the overlay" behavior. Only the signing policy chosen while the file is rejected changes.
- Loud: the local TUI status bar shows a persistent warning while config.toml is rejected, until the file loads again. `argus doctor` now reports the agent signing line as `BROKEN: config.toml rejected: <error>` for any rejected file, not only one that names `agent-key`, because commits now fail in every case. The daemon's existing one-time slog warning stays.
- Named follow-ups, out of scope here: a web SPA banner and a macOS app banner. Both clients can already read the rejection through `GET /api/config` (field `ConfigFileError`), so neither needs a daemon change.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `agent-git-policy`: "Fail-loud signing" gains the rejected-config and missing-config scenarios and the human-visible warning. "Agent signing key doctor check" reports any rejected config.toml as BROKEN.

## Impact

- `internal/config`: a `Config.ConfigFileError` runtime field (`toml:"-"`), set by `FileLoader.Apply` on a rejected file and cleared otherwise. `SelectsAgentKey` is removed because doctor no longer needs it.
- `internal/agent`: `BuildCmd` and `git_policy.go` pick the fail-closed signing env when `ConfigFileError` is set and export `ARGUS_GIT_SIGN_CONFIG_ERROR` to the child. The variable is stripped from an inherited environment otherwise. This touches the supervisor spawn surface, so the digest is re-recorded.
- `cmd/argus`: the `-Y sign` helper refuses first when `ARGUS_GIT_SIGN_CONFIG_ERROR` is set, without reading the key file or contacting the daemon. Doctor's signing line no longer depends on whether the file names `agent-key`.
- `internal/tui`: a persistent status-bar config warning, local and remote (the remote TUI reads `GET /api/config`).
- Running sessions keep their environment until restarted or recycled, as today. A stale session-supervisor binary predates this change and still runs `inherit`; restart it after upgrading.
