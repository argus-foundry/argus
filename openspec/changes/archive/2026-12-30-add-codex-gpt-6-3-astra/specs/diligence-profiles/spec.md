## MODIFIED Requirements

### Requirement: GPT-6.2 Codex model selection and seed tiers

The curated Codex model list SHALL be exactly `gpt-6.2-sol`, `gpt-6.2-astra` and `gpt-6.3-astra`, in that order. Profile validation, explicit task creation, schedule validation and model delivery SHALL accept only these ids for Codex when no configured model-list override replaces the curated list, and SHALL treat every other Codex id (including the previously selectable `gpt-6.1-sol`, `gpt-6-sol`, `gpt-6-astra`, `gpt-6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-5.6-luna` and `gpt-5.5`) as not selectable.

A persisted task whose stored model is no longer selectable SHALL still launch on restart or resume: the stale model is ignored and resolution falls through to the profile model and then the backend default, with no `--model` flag carrying the stale id.

The embedded `default` and `customer_grade` profiles SHALL use `gpt-6.2-astra` for their heavy-tier Codex choices and `gpt-6.2-sol` for every other Codex choice, including the former `gpt-6-luna` choices, since no GPT-6.2 Luna exists. Existing installed profiles SHALL remain untouched.

#### Scenario: Curated Codex models can be selected and delivered

- **WHEN** a Codex backend uses the curated model list
- **THEN** `gpt-6.2-sol`, `gpt-6.2-astra` and `gpt-6.3-astra` are selectable and valid profile choices, and a task resolved to any of these models receives that model through the existing model-delivery mechanism

#### Scenario: Older Codex ids are no longer selectable

- **WHEN** a task creation, schedule create/update, or profile names `gpt-6.1-sol` (or any other Codex id outside the curated list) for a Codex backend with no configured model-list override
- **THEN** the id is rejected as not allowed for that backend

#### Scenario: A task pinned to a dropped id still resumes

- **WHEN** a persisted Codex task whose stored model is `gpt-6.1-sol` is restarted or resumed
- **THEN** it launches without a `--model` flag for that id, using the profile model or backend default instead

#### Scenario: Seed profiles keep heavy and light tiers

- **WHEN** the embedded default or customer_grade profile is loaded
- **THEN** every heavy-tier Codex choice uses `gpt-6.2-astra` and every other Codex choice, including each former Luna choice, uses `gpt-6.2-sol`
