# Ralph review: add-agent-signing-key

Review base: feature HEAD `91e997ae`.

The ralph fix agent's session ran unsandboxed and is gone, and its findings list did not survive. This report rebuilds findings A-I from the fix commits, the three uncommitted test files it left behind, and the finishing brief. The letters for A-D follow commit order. F is inferred (see below).

## Findings and resolutions

- **A. A panicking key resolve wedged the key holder.** Later signing requests would block forever. Fixed in `0d9bcca1`: cleanup is deferred and the panic becomes a named unresolved-key error. Test: `TestKeyHolder_PanicDoesNotWedge`.
- **B. Key fields were cached for the life of the process.** A rotated key never reached new sessions without a supervisor restart. Fixed in `d908a0f1` with `agent.ResolveUncached`; only the 1Password bootstrap stays memoized. Tests: `TestResolveUncached_BypassesMemo`, `TestResolveUncached_OpKeepsMemoizedBootstrap`, `TestAgentSigningEnvFor_PublicKeyUncached`, `TestNewGitSigner_ResolverUncached`.
- **C. A public key that failed to resolve at launch gave an unclear commit error.** Fixed in `57530714`: the helper refuses the empty key file without contacting the daemon, and the rotation remedy text is consistent. Tests: `TestGitSignCommand_UnresolvedPublicKeyAtLaunch`, `TestGitSignCommand_RejectsSignatureFromOtherKey`.
- **D. Doctor reported `OFF` when a config.toml selecting `agent-key` was rejected.** Fixed in `7290eb3b`: it reports `BROKEN: config.toml rejected: <error>`. Tests: `TestAgentSigningKeyStatusFromFile`, `TestSelectsAgentKey`.
- **E. The README did not clearly warn about supervisor restarts.** Added a warning under the `[git]` setup steps: enabling or rotating may require a supervisor restart, which ends every running session.
- **F. Isolation scenarios did not cover `agent-key`.** Inferred from the spec commit `91e997ae` ("agent-key isolation scenarios"), which is part of the review base and widens "Child-only Git configuration isolation". No code change was pending. The pre-archive audit notes that host isolation and explicit-option precedence have no dedicated `agent-key` test.
- **G. An unreadable request body logged an empty task ID.** The sign route now logs `task=-`. All route log lines now carry a task ID or `-`; the daemon signer itself writes no log lines. Test: `TestGitSign_LogsTaskAndOutcomeOnly`.
- **H. Extra tests.** Tests for A-D shipped with their commits. The recovered uncommitted edits add refused callers (`Forwarded` header, plugin-scoped token, spoofed `X-Argus-Auth`), the invalid-JSON log line, and `TestVerify_MalformedBlobs`.
- **I. The design and proposal lagged the shipped behavior.** Updated for uncached key fields, rotation (daemon restart, then session restart or recycle), `api.enabled = false` (doctor report and runtime failure, not config validation), the fail-fast and verify-before-write steps, caller restrictions, and the new interfaces.

## Also fixed while finishing

- Merged `origin/master`. Master took supervisor spawn-surface versions 59 and then 60 (the second while CI was running), so this change is now 61, with the digest re-recorded.
- Fixed a gosec G115 lint failure in the new uncached-resolve test.

## Gate

`GIT_CONFIG_GLOBAL=/dev/null GOFLAGS=-p=1 make pre-pr` with `ARGUS_*` and `CODEX_HOME` unset: passed (exit 0).

## Pre-archive spec audit

An independent read-only agent audited the code this change touches, not the whole repository. No blocking findings: every delta requirement and scenario is implemented, and both MODIFIED requirements keep all base scenarios. `openspec validate --all --strict` passed 95 of 95.

Non-blocking items:

- **Sessions can read the private key (confirmed in code).** `BuildCmd` exports the `[secrets.op]` service-account token to every session, and the daemon reads the key with that account. Recorded in design.md as an open limitation.
- **A rejected config.toml falls back to `inherit`.** The whole overlay is dropped, so new sessions use the personal key, although "Fail-loud signing" says Argus must not fall back to it. Doctor reports `BROKEN`. A stale supervisor behaves the same way. The requirement wording was left unchanged.
- **Slow daemon startup (inferred, not reproduced).** A daemon that opens its socket but takes over 5s to answer discovery is treated as wedged, which is final.
- **Undocumented minor behavior.** The placeholder signing program when `os.Executable` fails, the helper's option handling, the 16 MiB body cap, 401s not reaching the signing log, and retrying non-timeout transport errors after a request was sent.
- **Test gaps.** `Serve` wiring `SetGitSigner`; end to end through `BuildCmd` and real discovery; real-git "no commit created" cases; `agent-key` resume/recycle and `--no-gpg-sign`.

## Still open

- Task 6.2, the live smoke test on Aaron's machine.
