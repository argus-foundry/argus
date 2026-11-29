## MODIFIED Requirements

### Requirement: Budget cap sized above measured per-call cost

For backends whose CLI supports a per-call USD budget (currently Claude), the system SHALL cap each LLM name request with a per-call USD budget set
comfortably above the measured per-call cost, so a normal prompt — including a
moderately long pasted one — does not exceed the cap and fail. The cap SHALL be
documented against the measured token usage, not a stale estimate. Codex naming SHALL explicitly use the `gpt-6.2-sol` model (the lighter of the two selectable Codex models) with low reasoning effort, rather than inheriting the task model; it SHALL NOT pass Claude’s budget flag or fall back to a more expensive model when unavailable.

#### Scenario: Normal call stays within budget

- **WHEN** Claude auto-naming runs for a typical task prompt
- **THEN** the per-call budget passed to the CLI exceeds the measured per-call cost with headroom, so the call is not terminated for exceeding budget

#### Scenario: Codex naming uses GPT-6.2 Sol

- **WHEN** Codex auto-naming runs for a task
- **THEN** the naming call passes `--model gpt-6.2-sol` regardless of the task's own model
