# Default Pi to Sonnet and gate Ollama warmup

## Why

Argus currently blocks every Pi launch on a hard-coded local Ollama `qwen3:32b` preload, even for cloud models. In the reported launch this added about 15 seconds before the terminal and task-list refresh.

## What changes

- Use `anthropic/claude-sonnet-5` on fresh Pi launches with no explicit selection. Keep existing command, task, profile, and backend model overrides.
- Only probe, start, and warm local Ollama when the Pi launch explicitly selects the `ollama` provider. Preload the selected model, not a hard-coded model. An explicit `--provider ollama` with no model keeps `qwen3:32b` as its fallback.
- Don’t inject the new Sonnet fallback on a true resume without an explicit model override; let Pi restore the conversation’s model. Don’t speculate about an unstated provider before launching.
- Keep existing Pi RPC deadlines and failure handling. The new behavior takes effect when the session owner runs the updated build; bump the supervisor spawn surface so `argus doctor` can detect a stale owner.

## Frontend parity

This changes the shared session launch path for TUI, web, and macOS. It adds no REST fields or client-specific controls and does not change task-list refresh timing relative to successful launch.
