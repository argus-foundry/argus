# Agent Git policy

## Purpose

Keep agent commit signing explicit and isolated from host configuration, and ensure agent Git test fixtures never depend on personal signing credentials.
## Requirements
### Requirement: Explicit agent commit-signing policy

Argus SHALL support `git.agent_commit_signing` with values `inherit`, `unsigned`, and `agent-key`. The default SHALL be `inherit`; unsupported values MUST fail configuration validation with an actionable message that names all three allowed values. When the value is `agent-key`, `git.agent_signing_key` MUST be an `op://` reference, and validation MUST reject a missing or non-`op://` reference. The policy SHALL apply through the common launcher to agent sessions regardless of initiating frontend or backend.

#### Scenario: Existing installations preserve signing

- **WHEN** the setting is absent or is `inherit`
- **THEN** Argus introduces no signing override and Git inherits the existing configuration

#### Scenario: Unattended signing policy enabled

- **WHEN** the setting is `unsigned` and Argus launches an agent session
- **THEN** ordinary commits in that process tree default to `commit.gpgsign=false` without invoking a configured signer

#### Scenario: Agent key policy enabled

- **WHEN** the setting is `agent-key` with a valid `agent_signing_key` and Argus launches an agent session
- **THEN** the session's command-scope Git configuration sets `commit.gpgsign=true`, `gpg.format=ssh`, `user.signingkey=key::<agent public key>`, and `gpg.ssh.program` to the absolute path of the argus executable

#### Scenario: Invalid policy

- **WHEN** configuration contains a value other than `inherit`, `unsigned`, or `agent-key`
- **THEN** validation rejects it and names the allowed values

#### Scenario: Agent key policy without a key reference

- **WHEN** the setting is `agent-key` and `agent_signing_key` is empty or not an `op://` reference
- **THEN** validation rejects the configuration and names `git.agent_signing_key`

### Requirement: Child-only Git configuration isolation

The signing override MUST be injected only into the spawned agent process environment, preserving existing command-scope Git entries and applying after backend environment mappings. Argus MUST NOT modify global Git configuration, SSH configuration, keychain data, or shared repository configuration to apply the policy. Explicit Git command-line options SHALL retain Git's normal precedence. The policy SHALL be documented as process-scoped rather than branch-enforced.

#### Scenario: Existing command-scope configuration

- **WHEN** an `unsigned` or `agent-key` session inherits command-scope Git settings
- **THEN** unrelated entries remain effective and the policy's entries are appended after them, so the configured signing policy deterministically governs default commit signing

#### Scenario: Host isolation

- **WHEN** an `unsigned` or `agent-key` agent session is launched
- **THEN** a Git command launched outside that agent process tree continues to observe its prior signing configuration and all host configuration files remain unchanged

#### Scenario: Explicit signing requested

- **WHEN** a caller passes an explicit signing option to Git within an `unsigned` or `agent-key` session
- **THEN** Git processes that option according to its normal precedence (an explicit `--no-gpg-sign` can still produce an unsigned commit; Argus itself never falls back to unsigned)

### Requirement: Policy lifecycle and observability

Fresh launches, resume, and recycle SHALL apply the configured signing policy consistently. Existing running sessions SHALL retain their current environment until restarted. Logs MUST identify the selected policy and task without credential values.

#### Scenario: Session resumed after policy change

- **WHEN** a task is resumed or recycled after the configured signing policy changes
- **THEN** the replacement agent receives the new policy and a credential-free policy log entry is emitted

### Requirement: Hermetic agent Git fixtures

Affected agent tests that initialize repositories and commit fixtures MUST isolate system/global Git configuration before the fixture's first Git operation. They MUST NOT contact the real signing agent, live daemon, or real Argus data directory. Signing-policy tests SHALL use synthetic configuration and a controlled failing signer to prove the unsigned policy avoids signing independently of the developer's machine.

#### Scenario: Developer has interactive global signing

- **WHEN** fixture tests run with synthetic global signing configured to fail
- **THEN** fixture creation succeeds through explicit test isolation and policy-specific tests independently prove inherit versus unsigned behavior

### Requirement: Daemon-held agent signing key

When the policy is `agent-key`, the daemon's signing service SHALL resolve the private key on its first signing request from `<agent_signing_key>/private key?ssh-format=openssh` through the configured 1Password service account. With supervision enabled, one session-supervisor holder SHALL sign for all agents and coordinators and survive changes to the daemon process. With supervision explicitly disabled, the daemon SHALL hold the signer for its own process lifetime. The private key MUST exist only in memory and MUST NOT reach disk, environment variables, arguments, daemon or supervisor RPC, or agent sessions. Agent sessions SHALL receive only the public key. The holder MUST compare the derived public key with `<agent_signing_key>/public key` before retaining the signer. It SHALL share an in-progress load and memoize only success for the active reference. A changed reference SHALL replace the holder. Key fields SHALL bypass the process-wide secret memo. A valid, nonblank service-account token already present in the signing process SHALL take precedence over the configured bootstrap source. A failed authenticated read MUST surface the failure without interactive desktop-auth fallback.

#### Scenario: Daemon restarts with a warm supervisor

- **WHEN** an agent has signed with a supervisor-held key and the daemon restarts while that supervisor stays up
- **THEN** agents from any coordinator continue to sign using that holder without resolving the key or bootstrapping 1Password again

#### Scenario: Several agents first need signing at once

- **WHEN** several agents sign concurrently before the holder initializes
- **THEN** they share one private-key load and receive signatures from the same validated signer

#### Scenario: Rotated key picked up by new sessions

- **WHEN** the key behind the same reference is rotated in 1Password
- **THEN** newly launched sessions can receive the new public key and reject signatures from the previously loaded signer, and the mismatch error names a new reference or a supervisor restart followed by recycling affected sessions as the remedy

#### Scenario: Signing reference changes

- **WHEN** the signing reference changes in live configuration
- **THEN** the next signing request loads the new reference and the former holder is discarded

#### Scenario: Public key unresolved at launch

- **WHEN** a session launched while its public key could not be resolved attempts a commit
- **THEN** the commit fails with a cause naming the unresolved agent signing public key and its remedy, without requesting a signature

#### Scenario: Private key never reaches a session

- **WHEN** an agent session is launched under the `agent-key` policy
- **THEN** the session environment, arguments, and launch files contain the public key and no private key material

#### Scenario: Recovery after a failed resolution

- **WHEN** the private key fails to resolve on one signing request and resolves on a later request
- **THEN** the later request signs successfully without a process restart

#### Scenario: Mismatched key halves

- **WHEN** the private key's derived public key differs from the item's public key field
- **THEN** signing fails with a named mismatch cause and no signature is produced

#### Scenario: Existing service-account credential

- **WHEN** the signing host already has a nonblank service-account credential in its environment
- **THEN** the first lookup uses that credential without running the configured bootstrap command

#### Scenario: Desktop integration is enabled in the host environment

- **WHEN** Argus reads either signing key field from 1Password
- **THEN** it uses only the service-account credential, disables desktop integration and disk caching for the child process, and fails closed if the credential is unavailable or rejected

### Requirement: Git-only signing service

The daemon SHALL expose `POST /api/git/sign`, which accepts a namespace, data, and task ID and returns an armored SSHSIG signature produced in process with the agent key. The service MUST refuse any namespace other than `git`. It MUST answer with a named error when the policy is not `agent-key` or the key is unavailable. It SHALL log each request with task ID and outcome, and MUST NOT log the data or key material. The route MUST accept only loopback callers presenting the daemon's master token. Per-device tokens and non-loopback callers, such as Tailscale peers, MUST be refused.

#### Scenario: Remote device token refused

- **WHEN** a request arrives from a non-loopback address, or carries a per-device token instead of the master token
- **THEN** the service refuses it and produces no signature

#### Scenario: Git signature produced

- **WHEN** a valid request with namespace `git` arrives under the `agent-key` policy
- **THEN** the response contains a signature that `ssh-keygen -Y verify -n git` accepts for the agent public key

#### Scenario: Other namespace refused

- **WHEN** a request names a namespace other than `git`
- **THEN** the service refuses it and produces no signature

#### Scenario: Request logged without secrets

- **WHEN** any signing request completes or fails
- **THEN** a log line records the task ID and outcome, and contains neither the signed data nor key material

### Requirement: ssh-keygen-compatible signing helper

When invoked with `-Y` as its first argument, the argus executable SHALL act as Git's `gpg.ssh.program`. For `-Y sign`, it SHALL read the data file and request a signature from the daemon. It MUST verify that the returned signature is a valid `git`-namespace SSHSIG over that data made by the public key Git passed with `-f`, and it SHALL write it to `<data file>.sig` only when that check passes, exiting zero. For every other `-Y` operation, it SHALL execute the system `ssh-keygen` with the same arguments. Every daemon call the helper makes, including discovery, MUST be bounded by a timeout.

#### Scenario: Signature from a different key rejected

- **WHEN** the daemon returns a signature made by a key other than the session's configured public key (for example, after the key was rotated and the daemon has not reloaded)
- **THEN** the helper fails the commit with a named key-mismatch cause and writes no `.sig`

#### Scenario: Wedged daemon

- **WHEN** the daemon accepts the connection but never answers discovery or signing
- **THEN** the helper times out and fails the commit with a named cause instead of hanging

#### Scenario: Commit signed through the helper

- **WHEN** an agent session under the `agent-key` policy runs `git commit`
- **THEN** the commit carries an SSH signature that verifies against the agent public key, and no interactive prompt occurs

#### Scenario: Verification passes through

- **WHEN** Git invokes the helper with `-Y verify` or `-Y find-principals`
- **THEN** the system `ssh-keygen` runs with the same arguments and its result is returned unchanged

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

### Requirement: Signing failures identify the failed step

The host signing service SHALL record REST authentication failures, invalid requests, supervisor connectivity and timeouts, key resolution and credential bootstrap failures, key mismatch, and signing failures in daemon slog with task attribution when known. It SHALL return safe, specific failure reasons to the signing helper. The helper SHALL identify its failing step and reason on stderr, including discovery, REST authentication, connection, timeout, request and response handling, local file handling, and verification. It SHALL report helper-only failures to a reachable daemon using a bounded local diagnostic call, except when the launch config rejection precludes daemon contact. Logs and errors MUST exclude credentials, private key material, raw resolver output, commit payloads and signatures.

#### Scenario: Bootstrap and field lookup are distinct

- **WHEN** credential bootstrap fails, or bootstrap succeeds and `op read` fails
- **THEN** stderr and daemon slog name the respective failing step and a safe reason, and no signature is written

#### Scenario: REST authentication rejects the request

- **WHEN** the signing endpoint rejects a missing, invalid, or ineligible token
- **THEN** daemon slog records the auth failure and the helper reports the auth rejection without exposing the token

#### Scenario: Client-side verification fails

- **WHEN** the daemon returns a signature that the helper cannot verify
- **THEN** the helper logs the verification failure to stderr and to the reachable daemon and writes no signature

#### Scenario: Daemon unavailable

- **WHEN** the helper exhausts bounded daemon discovery or connection retries
- **THEN** stderr names the failure and the commit fails with no signature

### Requirement: Supervisor signing RPC preserves local signing policy

The signing operation SHALL be available on the owner-restricted supervisor socket to a caller authenticated with the local master token. It MUST enforce live signing policy, Git-only namespace, and a bounded payload. Its reply MUST contain only the signature or a safe failure. A daemon configured to use supervision MUST fail closed when the configured owner is unavailable or lacks the signing RPC.

#### Scenario: Supervisor predates signing support

- **WHEN** supervised signing is requested against a supervisor with an older protocol
- **THEN** signing stops with an actionable version error and does not load a replacement signer in the daemon

#### Scenario: Direct supervisor call is unauthorized

- **WHEN** a caller reaches the supervisor socket without valid signing authorization
- **THEN** it receives no signature and triggers no key lookup

### Requirement: Web and macOS rejected config warning

The web SPA/PWA and the native macOS app SHALL show a persistent warning whenever a successful daemon config snapshot reports a non-empty `ConfigFileError`. The warning SHALL say that config.toml was rejected, include the daemon's load error as literal text, and explain that Argus is using defaults with config overrides ignored and agent commit signing blocked. The warning SHALL remain visible in the main app while navigating tasks and SHALL have no dismiss action. Each client SHALL recheck the configuration while open.

#### Scenario: Config rejected on connect or refresh

- **WHEN** an authenticated client receives a config snapshot with a non-empty `ConfigFileError`
- **THEN** it shows the warning and renders any markup characters in the load error as literal text

#### Scenario: Known rejection survives a failed request

- **WHEN** a config request fails after the client has shown the warning
- **THEN** the client retains the warning

#### Scenario: Config loads on a later refresh

- **WHEN** a later successful config snapshot reports an empty or absent `ConfigFileError`
- **THEN** the client clears the warning

### Requirement: Launch reuses the agent public key

When the policy is `agent-key`, each launching process SHALL keep the last successfully resolved agent public key per `agent_signing_key` reference. A launch SHALL use a kept key without waiting on 1Password. When the kept key is older than one minute, the launch SHALL start at most one background re-resolution for that reference, and a successful re-resolution SHALL replace the kept key. A failed resolution MUST NOT replace or create a kept key. Only the public key SHALL be kept this way. The private key path is unchanged.

#### Scenario: Repeat launch does not wait on 1Password

- **WHEN** a public key for the configured reference was resolved by an earlier launch in the same process
- **THEN** the next launch builds its command with that key without running a 1Password read first

#### Scenario: Rotated key still reaches new sessions

- **WHEN** the key behind the same reference is rotated and a launch occurs more than one minute after the kept key was resolved
- **THEN** a background re-resolution replaces the kept key, and later launches receive the new public key

#### Scenario: Failed resolution is not kept

- **WHEN** resolving the public key fails at launch and no key is kept
- **THEN** that session launches with the unresolved-key cause, and the next launch tries to resolve again

