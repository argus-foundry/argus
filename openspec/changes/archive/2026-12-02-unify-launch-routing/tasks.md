## Approval gate

- [x] Approve the launch-time policy, strict Claude-window checks and no-eligible-route behavior.
- [x] Operator attestation: both Pi OAuth logins correspond to their respective default Argus quota accounts. This is not an automated identity check. Named bindings remain unverified.

## Delivery

- [x] Verify exact local Pi catalog entries and credential mode without copying secrets. Preflight returned `ready` / `oauth` for `anthropic/claude-sonnet-5-5` and `openai-codex/gpt-6.2-sol`; the operator supplied the default-account binding. The actual owner rechecks auth mode and availability at launch. Live entitlement/billing smoke is a deployment follow-up, not asserted by this check.
- [x] Build the pure snapshot/target/decision evaluator and strict window fixtures; run the existing ordered/headroom, dynamic, account and coordinator routing regression tests.
- [x] Adapt daemon quota telemetry and Pi auth to the evaluator, with bounded typed handoff and stock OAuth-only launch checks in the PTY owner. The owner does not infer subscription identity from a `ready` response.
- [x] Wire opt-in Pi policy, reservations and compensation, shared daemon/supervisor persistence, and same-session resume. Bypass legacy Ollama prelaunch for hosted policy launches; preserve it for local Pi.
- [x] Expose cache-only preview/settings and applied decisions separately from the observed session model; render them in TUI, Web and macOS; update README and gotchas.
- [x] Implement legacy shadow, explicit cutover, and divergence-safe rollback on the shared backend/account selector; add ranking parity and pin tests.
- [ ] Deployment follow-up: run shadow on real normal task, schedule and Hera traffic before enabling cutover. Retire old tier syntax/controls only after live validation.
- [x] Run targeted, stubbed end-to-end, Web and macOS SDK tests.
- [x] Build the macOS app with SwiftPM's native build engine; the default engine's SwiftTerm Metal step is blocked on this host.
- [ ] Deployment follow-up: run full gate on the release revision, then exercise both real subscription targets from the installed daemon/supervisor without assuming local OAuth readiness proves entitlement.
