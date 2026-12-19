## MODIFIED Requirements

### Requirement: Antigravity command construction

The system SHALL deliver an antigravity task's prompt through the backend's configured prompt flag, defaulting to `--prompt-interactive` when none is configured, because agy rejects positional prompts. It SHALL inject `--model <id>` for a resolved model unless the command already names `--model`. It SHALL map `defaults.permission_mode` to agy flags — bypass-active to `--dangerously-skip-permissions --settings '{"toolPermission":"always-proceed"}'` (the settings override is session-only; an organization admin ceiling MAY cap the effective mode), accept-edits to `--mode accept-edits`, plan and bypass-allow to `--mode plan`, default to no flag — and SHALL inject nothing when the command already names `--dangerously-skip-permissions` or `--mode`. It SHALL prepend Argus's routing content to the first prompt, as for codex and opencode.

#### Scenario: Prompt via prompt-interactive
- **WHEN** a new antigravity session with a prompt is built from a backend with no configured prompt flag
- **THEN** the command carries `--prompt-interactive` followed by the quoted prompt

#### Scenario: Permission mode mapped
- **WHEN** the permission mode is accept-edits
- **THEN** the antigravity command carries `--mode accept-edits`

#### Scenario: Bypass-active requests always-proceed
- **WHEN** the permission mode is bypass-active and the command has no permission flag
- **THEN** the antigravity command carries `--dangerously-skip-permissions` and `--settings '{"toolPermission":"always-proceed"}'`

#### Scenario: Hand-edited permission flag wins
- **WHEN** the antigravity command already contains `--dangerously-skip-permissions`
- **THEN** no permission flag is injected
