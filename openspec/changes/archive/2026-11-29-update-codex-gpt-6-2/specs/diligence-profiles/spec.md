## ADDED Requirements

### Requirement: GPT-6.2 Codex model selection and seed tiers

The curated Codex model list SHALL include `gpt-6.2-sol` and `gpt-6.2-astra` before its existing entries, retaining every previously selectable id. Profile validation and model delivery SHALL accept these ids for Codex when no configured model-list override replaces the curated list.

The embedded `default` and `customer_grade` profiles SHALL replace their `gpt-6-sol` choices with `gpt-6.2-sol` and their `gpt-6-astra` choices with `gpt-6.2-astra`, preserving their existing archetype tiers and `gpt-6-luna` choices. Existing installed profiles SHALL remain untouched.

#### Scenario: GPT-6.2 models can be selected and delivered

- **WHEN** a Codex backend uses the curated model list
- **THEN** `gpt-6.2-sol` and `gpt-6.2-astra` are selectable and valid profile choices, and a task resolved to either receives that model through the existing model-delivery mechanism

#### Scenario: Existing ids remain valid

- **WHEN** a task or profile names a previously selectable Codex model
- **THEN** the GPT-6.2 refresh does not remove that model from the curated list

#### Scenario: Seed profiles preserve heavy and light tiers

- **WHEN** the embedded default or customer_grade profile is loaded
- **THEN** every former Sol choice uses `gpt-6.2-sol`, every former Astra choice uses `gpt-6.2-astra`, and all Luna choices remain unchanged
