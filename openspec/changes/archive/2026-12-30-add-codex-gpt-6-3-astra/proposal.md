## Why

Codex offers GPT-6.3 Astra as `gpt-6.3-astra`. Argus needs to recognize that ID so users can select it for Codex tasks, schedules and diligence profiles.

## What Changes

- Append `gpt-6.3-astra` to the curated Codex list alongside both GPT-6.2 models.
- Expose the expanded list through the TUI and web pickers and the existing backend metadata endpoint.
- Bump the supervisor spawn surface so a running supervisor can detect the change in model delivery.

## Non-Goals

- Profile tier choices, Codex auto-naming and usage pricing are outside the scope of this model selection change.
- The macOS task model picker remains a follow-up. ArgusKit already exposes backend model metadata and supports submitting an explicit task model.
