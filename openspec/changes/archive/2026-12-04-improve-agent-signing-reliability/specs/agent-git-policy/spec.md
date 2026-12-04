## MODIFIED Requirements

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

## ADDED Requirements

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
