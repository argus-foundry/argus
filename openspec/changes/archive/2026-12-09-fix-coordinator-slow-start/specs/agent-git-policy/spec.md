## ADDED Requirements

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
