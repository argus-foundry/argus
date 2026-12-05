## ADDED Requirements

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
