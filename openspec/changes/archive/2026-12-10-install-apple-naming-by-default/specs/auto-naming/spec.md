## ADDED Requirements

### Requirement: Normalize short Apple Intelligence titles

Argus SHALL accept short, single-line Apple Intelligence titles containing ASCII words separated by spaces or hyphens by converting them to kebab-case and applying the existing slug validator. Normalization SHALL NOT change the backend naming parser, retry policy, timeout, or rename guards.

#### Scenario: Apple Intelligence returns a spaced title

- **WHEN** the helper returns `dark mode - settings` or `crash fix`
- **THEN** the candidate becomes `dark-mode-settings` or `crash-fix` and is eligible for rename

#### Scenario: Apple Intelligence returns unusable output

- **WHEN** output is multiline, has unsupported separators, or exceeds the slug limits after normalization
- **THEN** Argus rejects it and follows the existing fallback behavior without logging raw model output
