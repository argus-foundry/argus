# assistant-notes Specification

## Purpose
Let tasks send notes to external assistants over HTTP webhooks.

## Requirements

### Requirement: Assistant target configuration
Argus SHALL accept named assistant targets, each with a webhook URL and an optional secret, plus a default target name, from TUI Settings and from `[assistants]` in config.toml. A config.toml entry SHALL win over the stored entry of the same name. Secrets SHALL be masked in the TUI, SHALL NOT be logged, and SHALL NOT be served over REST.

#### Scenario: Secret is masked
- **WHEN** a target with a literal secret is shown in Settings
- **THEN** the secret's characters are not drawn

#### Scenario: Config is served over REST
- **WHEN** a client reads `GET /api/config`
- **THEN** no assistant target, URL or secret is included

### Requirement: Target resolution
`assistant_note_send` SHALL resolve `agent` case-insensitively against the configured names, use the default when `agent` is omitted, and fall back to the default while forwarding the requested name when `agent` has no entry.

#### Scenario: Unknown agent with a default
- **WHEN** `agent` is `grok`, no `grok` target exists and the default is `lumi`
- **THEN** the note is posted to `lumi` with `"agent": "grok"`

#### Scenario: Nothing resolves
- **WHEN** no default target is configured and `agent` is omitted or unknown
- **THEN** the tool returns an error listing the configured targets

#### Scenario: Nothing configured
- **WHEN** no target is configured
- **THEN** the tool is not listed, and a call returns an error saying no assistant webhook is configured

### Requirement: Webhook delivery
The daemon SHALL POST JSON with `Content-Type: application/json`, adding `Authorization: Bearer <secret>` when a secret is configured, within a bounded timeout. It SHALL NOT follow redirects, and SHALL report a non-2xx status as an error without exposing the secret.

#### Scenario: Caller metadata
- **WHEN** the caller resolves to a task
- **THEN** the body carries its project, task id, task name, branch, status and a timestamp

#### Scenario: Non-2xx response
- **WHEN** the webhook answers 500
- **THEN** the tool returns an error naming the target and status
