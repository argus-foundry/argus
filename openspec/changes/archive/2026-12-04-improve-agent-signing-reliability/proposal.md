## Why

After a daemon restart on December 2, 2026, an agent that had signed successfully hit three private-key resolution failures. The logged error omitted the underlying cause, and every daemon restart discarded the signer and required another trip through 1Password.

## What changes

- Resolve the private key on the first signing request and share one in-memory signer across agents and coordinators. A daemon restart keeps the signer when the session-supervisor stays up.
- Identify the failing step in Git's stderr and record failures in daemon slog when the daemon is reachable. Keep signing mandatory and keep the private key out of files, environment variables, Argus RPC, and logs.
- Reuse a service-account token already present in the signing process. When a token needs resolving, report whether the bootstrap or the 1Password read failed.
- Bump the supervisor RPC version and update its surface digest for the signing operation.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `agent-git-policy` covers the shared signer's lifetime, failure diagnostics, and key rotation.

## Impact

- The helper, local REST handler, session-supervisor RPC, secret resolver, and `argus doctor` share the signing diagnostics. REST keeps its existing endpoint, authentication, and response shape.
- The TUI, web, and macOS clients need no frontend change. Agents in all three use the same Git helper and daemon. Supervisor upgrades follow the existing protocol skew and restart workflow.
