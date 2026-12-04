## ADDED Requirements

### Requirement: Builtin Argus artifact skill

Argus SHALL ship a portable `argus-artifact` Agent Skill whose description includes “write an Argus artifact”. Argus SHALL deliver it through existing builtin skill discovery, including Pi's session-scoped skill directory. Artifact reference guidance SHALL direct artifact requests to the skill wherever builtin routing is delivered.

#### Scenario: Write an Argus artifact

- **WHEN** the user asks to write an Argus artifact
- **THEN** the skill directs the agent to create a self-contained `.html` file in the task worktree or a temp directory and call `artifact_register`
- **AND** the tool call uses `ARGUS_TASK_ID` as `id` when available, or the task's working directory as `cwd`
- **AND** after success the agent reports the registered filename and where to view it in Argus

#### Scenario: Open or reveal a registered artifact

- **WHEN** the user asks to open or reveal a registered task artifact
- **THEN** the skill directs the agent to call `artifact_open` with the registered filename and task identity, passing `reveal: true` for Finder

#### Scenario: Explicitly publish to Claude.ai

- **WHEN** the user explicitly requests Claude.ai publication or an update
- **THEN** the skill directs the agent to use `artifact_publish` with the task identity, title, HTML path, and the account from `ARGUS_ARTIFACT_ACCOUNT`
- **AND** an update includes the existing artifact link in `update` and success is reported using the returned URL
- **AND** when the home account is unset, the skill reports the missing configuration and preserves the local file

#### Scenario: Publishing account is unavailable

- **WHEN** `artifact_publish` reports `status: "unavailable"`
- **THEN** the agent reports the saved task artifact and its path when returned, and asks the user whether to publish through a listed account, open or reveal the saved copy, or park it for later
- **AND** options are limited to the returned accounts and saved copy, and the agent uses a different account only after the user chooses it, with no fallback publisher

#### Scenario: Artifact MCP tool is unavailable

- **WHEN** the requested artifact MCP tool is missing
- **THEN** the skill directs the agent to explain the limitation and provide any generated local file path without claiming registration, opening, or publication
