## ADDED Requirements

### Requirement: Pi launch defaults to Sonnet without warming unrelated models

Argus SHALL use `anthropic/claude-sonnet-5` as the fallback model for a fresh Pi session with neither a model nor a provider explicitly selected. An explicit model in the Pi backend command SHALL retain precedence over injected model flags; otherwise the valid task model, profile model, and configured backend model SHALL retain their existing precedence. An explicit provider SHALL NOT be overridden by the Sonnet fallback. On true resume without an explicit model selection, Argus SHALL NOT inject a fallback model.

Argus SHALL only invoke its local Ollama prelaunch path when the effective launch selection explicitly identifies the `ollama` provider, either by a provider-qualified model or a provider flag. It SHALL preload the effective Ollama model ID, preserving tags such as `:32b` and excluding any Pi thinking suffix. On a fresh launch with only `--provider ollama` and no model selected, Argus SHALL use `qwen3:32b` for both launch and preload. If there is no identifiable model on a true resume, Argus SHALL leave model selection to Pi and skip the preload. Local Ollama prelaunch failure SHALL continue to prevent the Pi process from starting.

#### Scenario: Fresh Pi task without overrides

- **WHEN** a fresh Pi task has no configured or explicit model or provider selection
- **THEN** Argus launches it with `--model anthropic/claude-sonnet-5` without contacting Ollama

#### Scenario: A cloud override supersedes the fallback

- **WHEN** a Pi task specifies an OpenAI Codex model, or the backend command explicitly selects a cloud provider and model
- **THEN** Argus preserves the explicit selection without contacting Ollama

#### Scenario: Explicit Ollama model

- **WHEN** a Pi task selects `ollama/qwen3:8b`
- **THEN** Argus warms `qwen3:8b` before launching Pi and does not warm `qwen3:32b`

#### Scenario: Resume without a model override

- **WHEN** Argus resumes a saved Pi conversation with no explicit launch model
- **THEN** Argus does not force Sonnet or warm a guessed Ollama model
