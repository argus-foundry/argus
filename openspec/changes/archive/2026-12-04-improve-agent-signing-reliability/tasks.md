## 1. Regression tests

- [x] 1.1 Reproduce the post-bounce cache miss with two daemon instances and one supervisor. Assert a cold, concurrent load happens once, a warm bounce performs no resolver calls, and a changed reference replaces the holder.
- [x] 1.2 Test missing credentials, pre-exported credential precedence, bootstrap denial, resolver timeouts and exit failures, bad key halves, and safe diagnostics using fake subprocesses.
- [x] 1.3 Test supervisor auth and skew, REST auth and failure responses, discovery and connection handling, and helper verification before signature write. Assert diagnostic output excludes key material, tokens, and payloads.

## 2. Implementation

- [x] 2.1 Preserve actionable, sanitized secret-resolution errors through `KeyHolder`, launch-time public-key resolution, and `argus doctor` while retaining the bool interface existing secret callers use.
- [x] 2.2 Add authenticated supervisor signing and wire the daemon proxy with a cold-load deadline, live policy, request limits, and fail-closed behavior. Bump the protocol and record the surface digest.
- [x] 2.3 Log failures at the REST auth gate, handler and helper, and report helper-only outcomes to reachable daemon slog through a bounded diagnostic call. Keep Git verification and blocker instructions intact.
- [x] 2.4 Document the holder lifetime, rotation and diagnostic invariants in the daemon RPC gotchas.

## 3. Verification and delivery

- [x] 3.1 Run focused signing and supervisor tests with global Git configuration disabled and verify the same helper path applies across the TUI, web, and macOS.
- [x] 3.2 Archive the OpenSpec change in the branch, validate the resulting specs, and run `GIT_CONFIG_GLOBAL=/dev/null make pre-pr`.
- [ ] 3.3 Commit the change, open the PR through Iris, and verify CI is green. Leave the PR open for review.

PR publication and CI are tracked on GitHub after this archive is committed.
