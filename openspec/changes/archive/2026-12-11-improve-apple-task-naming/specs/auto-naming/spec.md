## ADDED Requirements

### Requirement: Give Apple Intelligence task-title examples

Argus SHALL instruct the on-device model to label the work rather than answer or execute the supplied task description. The Apple-specific instructions SHALL demonstrate turning a question into an action-and-subject title and allow the model to abstain when the work cannot be inferred. The task-backend naming instructions SHALL remain unchanged.

#### Scenario: Question-shaped naming request

- **WHEN** Argus asks Apple Intelligence for a name
- **THEN** the instructions include an example such as “Does this complex task naming request work now?” → `verify-task-auto-naming` and direct the model not to answer the question

#### Scenario: The local model abstains

- **WHEN** Apple Intelligence returns the designated abstention token
- **THEN** Argus treats it as unusable output and follows the existing fallback
