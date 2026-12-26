## ADDED Requirements

### Requirement: Board formatting guidance

The builtin `hera` skill SHALL state which Markdown Decide renders in board items, the main constructs it does not, and that code, globs, paths with symbols and Windows paths or regexes go in backticks. The builtin `hera-remind-me` skill SHALL carry the backtick rule. Both SHALL keep bodies short, with formatting optional.

#### Scenario: Agent writes a board body

- **WHEN** an agent loads the `hera` skill before posting
- **THEN** it learns what renders and that the TUI board shows anything beyond bold and lists as typed
