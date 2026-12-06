# chrome-redirect Specification

## Purpose
Keep agents in Argus tasks off the human's real Chrome and on Playwright, with a grant only the human can make.

## Requirements
### Requirement: Chrome tool calls are redirected to Playwright

Every Claude-family session Argus launches SHALL carry a `PreToolUse` hook matching `mcp__claude-in-chrome__*`. Inside an Argus task (`ARGUS_TASK_ID` set) the hook SHALL deny the call with a reason that names `browser_navigate`, `browser_snapshot`, `browser_take_screenshot` and `browser_close`, tells the agent to close the browser when done, and says only a human can allow Chrome, giving the task id and pointing to the README. The reason SHALL NOT name the config file or key that holds the grant.

#### Scenario: Chrome call inside a task

- **WHEN** an agent in an Argus task calls a claude-in-chrome tool with no grant
- **THEN** the call is denied with the Playwright guidance and the task id

#### Scenario: outside Argus

- **WHEN** the hook runs with `ARGUS_TASK_ID` unset, or for any other tool
- **THEN** it emits no decision and the call proceeds as usual

#### Scenario: Argus installs nothing global

- **WHEN** a Claude session is started outside Argus
- **THEN** it has no Chrome hook, because Argus writes none to user or project settings

### Requirement: Human-only Chrome grant

A task SHALL be allowed to use Chrome only when its task id is listed in `[chrome] allow_tasks` in `~/.argus/config.toml`. The hook SHALL read the file on every call. A grant SHALL emit no decision (normal permission rules still apply). An unreadable or invalid file SHALL deny. No REST, MCP or Settings surface SHALL write the grant.

#### Scenario: granted mid-session

- **WHEN** the human adds the task id to `allow_tasks` while the session is running
- **THEN** the next Chrome call is not denied by the hook

#### Scenario: another task's grant

- **WHEN** `allow_tasks` lists a different task id
- **THEN** the call is denied

#### Scenario: broken config file

- **WHEN** `config.toml` cannot be parsed
- **THEN** the call is denied and the reason says the config could not be loaded

### Requirement: Delivery through the launch settings

The hook SHALL be delivered in the single inline `--settings` JSON of the launch, merged with any other per-launch settings (plugin disable, resident policy). `[chrome] redirect = false` SHALL omit it. A backend command that already carries `--settings` SHALL be left as is and the skip logged.

#### Scenario: merged with plugin disable

- **WHEN** a Claude task launches with both features on
- **THEN** the command carries exactly one `--settings` holding both

#### Scenario: resident

- **WHEN** the resident launches
- **THEN** its policy JSON holds the Chrome hook alongside its own hooks

#### Scenario: redirect off

- **WHEN** `[chrome] redirect = false`
- **THEN** no Chrome hook is added

