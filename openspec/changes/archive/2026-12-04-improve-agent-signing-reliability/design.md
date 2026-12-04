## Context

The same task (`1796270770020708000`) signed successfully at 20:23 and 20:31 on December 2, 2026. `~/.argus/daemon.log` records daemon restarts at 20:40:35 and 20:40:45, then private-key resolution failures at 20:41:56, 20:43:41, and 20:46:07. Signing recovered by 22:14. Those requests passed REST authentication and reached the holder. `ux.log` contains no corresponding signing entries. The error stopped at “did not resolve” because the resolver discards the subprocess status and stderr and returns a boolean.

Aaron confirmed seeing a Touch ID prompt when approving this design in decision #1297. That points to 1Password desktop integration. The daemon and supervisor each memoize their bootstrap independently today, and the restarted daemon attempts a fresh bootstrap and private-key fetch even if the process already has a token. The logs do not establish which subprocess failed in the three recorded requests. A GitHub SSH authentication prompt during push is a separate path.

## Goals / non-goals

Keep one lazily loaded signing key in host memory across daemon-only restarts and make Git's stderr and daemon slog identify the actual failed step. Preserve the local Git signing contract across the TUI, web, and macOS. A supervisor restart or host reboot intentionally clears the signer.

## Decisions

### Keep the signer in the session-supervisor

Wire an authenticated `Daemon.GitSign` RPC on the supervisor service. The daemon continues to enforce REST's loopback and master-token gates and validates the Git namespace and request size. The supervisor independently authenticates the daemon using the existing local master token, checks its live signing policy and validates namespace and input size. The RPC carries the Git payload, attribution ID and authorization and returns an armored signature or a bounded safe error. Restrict the supervisor socket to its owner and never log RPC arguments, tokens, key material, or commit data. The supervisor resolves the private key inside the host process and retains only the validated parsed signer. Child processes receive only the public key. Existing single-flight loading shares one bounded, success-only attempt across coordinators. A new signing-key reference replaces the holder and a failed fetch remains retryable. An incomplete load cannot publish a signer for a superseded reference.

A daemon-only holder reproduces both restart problems. A dedicated signer process would survive the daemon but add another process lifecycle and authentication boundary. Disk-backed persistence, including an encrypted key cache or a separate Keychain copy of the private key, violates the memory-only requirement. The general-purpose SSH agent would expose a broader signing interface and share infrastructure with personal identities. The supervisor already has the required lifetime and keeps Git signing behind Argus's existing policy.

Explicitly disabled supervision retains the in-process signing mode. When supervision is enabled and the signer RPC is unavailable or too old, a commit fails with an actionable error and avoids a separate daemon key fetch. Budget the RPC for a cold lookup, including the credential bootstrap and two `op read` calls. Keep retries for daemon discovery or connection failures and keep errors returned by the signer final for that commit.

### Keep the bootstrap and signing diagnostics actionable

Use a nonblank service-account token already present in the signing process. Otherwise use the configured environment or Keychain bootstrap. Cold Keychain access can still present a macOS Keychain access dialog. Explicitly disable the 1Password CLI desktop integration and disk caching, and remove competing Connect and personal-account settings from the signing subprocess. Missing or rejected credentials fail before any interactive fallback. Apply this path to both key halves, including launch and the signing-key doctor check. Preserve launch-time public-key pinning and the helper's verification against Git's `-f` argument. The launcher's public-only lookup remains independent so new sessions can observe a rotation. [1Password CLI environment variables](https://www.1password.dev/cli/environment-variables) · [1Password service-account authentication](https://www.1password.dev/service-accounts/use-with-1password-cli)

Carry safe stage and reason information through key resolution, RPC, REST, and the helper. Distinguish missing binaries, unset credentials, Keychain denial or timeout, unsuccessful `op read`, empty fields, parse failures, public-key mismatch, signing, REST auth, discovery, connection, timeout, and verification. Preserve only approved categories, exit status, and sanitized context from subprocess errors. Log REST rejects at the auth gate as well as in the handler. For failures visible only to the helper, emit stderr immediately and report a fixed diagnostic code with task attribution to daemon slog over a bounded local call when possible. A rejected launch already logs its config failure at launch and keeps the no-daemon-contact behavior. During a daemon outage stderr remains available.

## Risks / trade-offs

- Rotating the item in place while the supervisor is warm leaves the old signer in memory. New sessions reject signatures from it. Use a new configured reference for a live rotation, or restart the supervisor for same-reference rotation, then recycle affected sessions.
- An uncached host launch can still need 1Password for the public half. Supervised launches and signing share the supervisor's service-account bootstrap memo across daemon restarts. A cold Keychain bootstrap can request user presence if the Keychain item requires it, and `argus doctor` runs a separate, explicitly invoked credential check. Neither signing-field lookup can invoke the 1Password desktop Touch ID integration. Standalone `op` commands or personal SSH operations can still use their own desktop integration.
- Subprocess output may contain sensitive material. Use structured outcomes and fixed diagnostics for recognized failures, with exit status for unknown errors.

## Migration plan

Bump `ProtocolVersion` and record the supervisor surface digest. Keep the existing supervisor running on skew and give signing callers the existing supervisor upgrade action. The initialized replacement loads the signer on its first request. Use a daemon-only replacement in tests to prove that subsequent bounces preserve a populated holder.

## Approval

Decision #1297 approved a supervisor restart for rotation behind the same reference. A dedicated reload command is outside this change.
