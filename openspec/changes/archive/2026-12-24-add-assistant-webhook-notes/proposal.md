## Why

Tasks can message each other but cannot hand a note to an assistant outside Argus (such as Lumi or Grok Bot). An HTTP webhook covers any of them.

## What Changes

- New `[assistants]` configuration: a default name plus named targets (`webhook_url`, `secret`), editable in TUI Settings → Assistants and overridable in config.toml.
- New MCP tool `assistant_note_send` that POSTs a note with caller task metadata to the resolved target.
- Targets and secrets are excluded from `GET /api/config`.

## Non-Goals

- Web and macOS settings surfaces for assistant targets (named follow-up `add-web-mac-assistant-settings`). `--remote` TUI shows the category read-only and empty, because targets are never served over REST.
- Retries, queueing or delivery history.
