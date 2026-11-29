## MODIFIED Requirements

### Requirement: Fail-loud signing

A signing failure MUST fail the commit. The helper SHALL retry connection failures to the daemon for up to 30 seconds and MUST treat any daemon error response as final. On failure it MUST exit non-zero with a message that names the cause and instructs the agent to report it to its coordinator as a blocker. Argus MUST NOT fall back to an unsigned commit or to the personal signing key.

When `config.toml` is present but rejected (unreadable, a TOML syntax error, or a validation failure), Argus MUST NOT launch agent sessions with the default `inherit` policy or with `unsigned`. Every launched agent session SHALL instead route commit signing through the signing helper, and the helper MUST fail every signing request without contacting the daemon. Its message MUST name the file and the load error, and MUST tell the user to run `argus doctor`. All other effects of a rejected file stay as they are: the overlay is discarded and the remaining settings come from the database and defaults. A missing `config.toml` is not a rejection, and the configured or default policy applies. While the file is rejected, the TUI status bar SHALL show a persistent warning that names the rejection and `argus doctor`. The warning SHALL clear once the file loads again.

#### Scenario: Key unavailable

- **WHEN** the agent key cannot be resolved and an agent commits
- **THEN** the commit fails, the error names the unresolved key, and no unsigned commit is created

#### Scenario: Daemon briefly unavailable

- **WHEN** the daemon is unreachable for less than 30 seconds during a commit
- **THEN** the helper retries and the commit succeeds signed once the daemon answers

#### Scenario: Daemon unavailable too long

- **WHEN** the daemon is unreachable for 30 seconds during a commit
- **THEN** the commit fails with a named cause and no unsigned commit is created

#### Scenario: config.toml rejected at launch

- **WHEN** `config.toml` exists but fails to parse or validate, and Argus launches an agent session
- **THEN** the session's command-scope Git configuration sets `commit.gpgsign=true`, `gpg.format=ssh`, and `gpg.ssh.program` to the argus executable, and does not leave signing to the inherited personal-key configuration

#### Scenario: Commit under a rejected config.toml

- **WHEN** an agent in a session launched while `config.toml` was rejected runs `git commit`
- **THEN** the commit fails without contacting the daemon, the error names `config.toml` and its load error and tells the user to run `argus doctor`, and no unsigned or personal-key-signed commit is created

#### Scenario: config.toml missing

- **WHEN** no `config.toml` exists and Argus launches an agent session
- **THEN** the configured policy applies (the default is `inherit`) and no rejection error reaches the session

#### Scenario: Rejection shown in the TUI

- **WHEN** `config.toml` is rejected while the TUI is running
- **THEN** the status bar shows a persistent warning naming the rejected `config.toml` and `argus doctor`, and the warning clears after the file loads successfully

### Requirement: Agent signing key doctor check

`argus doctor` SHALL report the agent signing key as `OFF` when the policy is not `agent-key`, `OK` when both key halves resolve and match and `api.enabled` is true, or `BROKEN: <cause>` otherwise. A rejected `config.toml` SHALL be reported as `BROKEN: config.toml rejected: <load error>` whatever policy the file names, because agent commits fail closed while the file is rejected. A disabled REST API SHALL be reported as `BROKEN: api.enabled is false`, because the helper reaches the daemon only over REST. The missing prerequisite MUST NOT be made a configuration validation error, because a validation failure discards the whole config.toml overlay. The check SHALL be advisory and MUST NOT change doctor's exit code, and it MUST NOT print key material.

#### Scenario: Healthy key

- **WHEN** the policy is `agent-key` and both halves resolve and match
- **THEN** doctor reports `OK` and its exit code is unaffected

#### Scenario: config.toml rejected

- **WHEN** config.toml fails to load or validate, so the overlay is discarded, whichever policy it names
- **THEN** doctor reports `BROKEN: config.toml rejected: <load error>` instead of `OFF`, and its exit code is unaffected

#### Scenario: REST API disabled

- **WHEN** the policy is `agent-key` and `api.enabled` is false
- **THEN** doctor reports `BROKEN: api.enabled is false`, and an agent commit fails immediately with that cause instead of retrying for 30 seconds

#### Scenario: Broken key

- **WHEN** the policy is `agent-key` and the key cannot be resolved
- **THEN** doctor reports `BROKEN` with the cause and its exit code is unaffected
