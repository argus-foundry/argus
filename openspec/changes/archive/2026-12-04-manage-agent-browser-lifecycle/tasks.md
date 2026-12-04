## 1. Review gate

- [x] 1.1 Read the survey, current launch/cleanup code, base specs and installed Playwright sources without browser experiments.
- [x] 1.2 Prepare proposal, design, tasks and capability deltas through spec-writer templates.
- [x] 1.3 Review in Plannotator, notify the coordinator, address annotations, and record Aaron's explicit approval before implementation or live browser experiments. Aaron returned “approved” on the proposal in folder-review session 66c5b81b-8169-4375-afd4-14a3f62dc656 on 2026-11-19; the proposed five-minute default stands, with no separate timeout answer submitted.

## 2. Resolve and test the launch contract

- [x] 2.1 Verify supported CLI precedence/plugin suppression with isolated fixture homes, select and record an approved exact MCP/Playwright/browser pin, and return material design changes for review.

  Execution note (2026-11-21): installed CLI source/help confirms selective suppression in Claude 2.1.330 and Codex 0.169.0; fixture verification remains pending. Playwright MCP is absent from the approved-server registry, so installing/materializing the managed runtime is blocked pending verifiable approval through #ai-help-desk. Aaron was asked for existing approval evidence. No runtime was installed and no browser experiments were run.

  Source approval (2026-12-03): Aaron explicitly approved Microsoft's Playwright distribution for this task, including obtaining the matching bundle. This supersedes the source-approval blocker above. Installation and smoke tests use isolated task-owned paths; sandbox write failures require an Argus path-grant request, and production deployment still requires separate confirmation. Implementation resumes with runtime and backend-delivery slices in parallel, followed by generation-scoped process integration, reviews, full validation and archival.

  Recovery (2026-12-03, 23:20 restart): exact dependencies and Chromium revision 1255 installed successfully in task-owned paths. Worker changes survived in `.Codex/worktree/browser-runtime`, `browser-delivery` and `browser-ownership`; interrupted jobs were restarted selectively. Runtime and process cleanup tests are progressing, but an intermittent sequential-launch identity check and independent review findings remain open. The live daemon and supervisor now both identify as `dd8866c8`; these are not this feature's build. Commit signing remains unavailable because the signing service cannot resolve its key. No unsigned fallback or production deployment was attempted.

  Recovery (2026-12-03, 23:35 restart): all worktrees and staged changes survived. The live daemon and supervisor both identify as `c52e6986` (spawn 70, stream 31), and read-only doctor reports the signing key is available again. The signing blocker is resolved subject to the next normal commit. Interrupted review fixes resume from saved files; the full delivering feature is still unvalidated and unarchived.

- [x] 2.2 Write failing policy tests for headless shell selection, explicit headed bundle, missing/mismatched revision, hostile inherited options, and nested sandbox preservation; assert default execution never targets installed Google Chrome.
- [x] 2.3 Write failing Claude/Codex launch matrix tests for account/user/project/plugin precedence, duplicates, unrelated tools, attachment exceptions, disabled/malformed sources, fresh/resume/recycle, and supervisor/in-process paths.
- [x] 2.4 Implement shared policy/config validation and task-scoped Family delivery; add pinned adapter installation/materialization and actionable conflict/missing-runtime errors.

## 3. Browser-job lifecycle

- [x] 3.1 Write fake-browser/transport and clock tests for sequential job closure, failure/cancellation, multiple in-flight calls, idle expiry racing resume, headed expiry in review, and attached-browser exclusion.
- [x] 3.2 Implement managed MCP adapter, explicit job start/finish, direct script runner with finally cleanup, finite idle/renewal policy, bounded cancellation and lazy reopen.
- [x] 3.3 Add shared Claude/Codex routing guidance for browser completion, explicit headed use, direct automation, and personal/attached-browser protection.

## 4. Process lifecycle and scanner

- [x] 4.1 Write failing tests for natural exit, full stop, replacement restart, removal, daemon bounce, rerender preservation, old-generation escalation, PID reuse and concurrent new ownership.
- [x] 4.2 Connect graceful close and identity-checked fallback to the supervisor/local owner lifecycle and worktree deletion ordering.
- [x] 4.3 Write failing scanner/reaper/doctor tests where one PID vanishes or becomes unreadable while another eligible orphan progresses; cover whole-scan failures and partial diagnostics.
- [x] 4.4 Implement candidate-local errors and exact selected macOS/Linux executable/helper recognition, preserving personal Chrome and Claude-in-Chrome.

  Execution note (2026-11-21): candidate-local errors, partial Capture/doctor results, and independent captured-process grace are implemented. Bundle selection and exact recognition remain pending. Full browserproc/doctor race suites and daemon browser-reaper race tests pass; coverage is 92.0% and 98.8% for browserproc and doctor. A PID-only mutation fails all five same-PID identity-change regression cases. Separate spec and quality/test-adversary reviews are clean for this slice. The overall change is incomplete and must not be archived yet.

## 5. Telemetry and documentation

- [x] 5.1 Test and implement allowlisted launch/lifecycle/skip telemetry, including launch failure attribution and secret/URL/content redaction.
- [x] 5.2 Update Reference docs, backend matrix and non-obvious gotchas; evaluate all three frontend stop/restart/remove paths and document browser-policy-settings-parity.
- [x] 5.3 Prepare PR follow-up list for ai-ron, Sketch, MerchantUI, sherlock and official Playwright plugin; do not modify those sources.

## 6. Verification and delivery

- [x] 6.1 After approval, run isolated disposable smoke jobs: default executable, sequential jobs, idle headed expiry, active/resumed operations, attached exclusion and every cleanup trigger; never use personal profiles.
- [x] 6.2 Run focused/race/coverage checks, hera-review plus test-adversary, fix findings, and pass full make pre-pr.

  Validation note (2026-11-21): scanner spec and quality/test-adversary reviews passed. Supervisor stream surface was bumped 20 → 21 with red/green digest and compatibility tests; spawn surface is unchanged. Build, vet, goimports, lint and vulnerability gates passed. The unrestricted full race/coverage run timed out across broad packages (including Hera, MCP and TUI); a final corrected retry with `GOFLAGS=-p=3` was stopped when host load averages were 288.74 / 297.07 / 287.09. The complete gate remains unpassed, coverage floor and workspace tests remain unverified by this run, and implementation commits are intentionally not pushed or presented as a ready PR. Retry on a quieter host with the same checks. Log: `/tmp/argus-headless-browser-pre-pr.log`.

  Recovery and validation (2026-11-27): the supervisor restart left all commits intact and the worktree clean. Integrated master `52a57a9c` via merge `cef449c9`, preserving its manifests/history and assigning scanner cleanup stream surface 30 (master is 29); spawn stays 59. Focused race tests and integration quality/test review passed. Full `GOFLAGS=-p=3 make pre-pr` then passed on the updated base: filtered Go coverage 88.3%, workspace tests 821/821, plus build, vet, formatting, lint and vulnerability checks. This supersedes the earlier validation blocker for the scanner slice. Log: `/tmp/argus-headless-browser-pre-pr-resume.log`. Playwright MCP is still absent from the registry on recheck; no runtime installation, browser experiments or deployment occurred. The overall feature remains incomplete and unarchived.

- [x] 6.3 Validate OpenSpec and pass the integrated code review, test-adversary review and pre-archive spec audit; prepare the delivering branch for archival before PR delivery.
- [x] 6.4 Record the current deployment surfaces and independently observed daemon/supervisor versions, and prepare the explicit production rollout gate below without claiming deployment.

## Delivery and production rollout gates

The implementation checklist above is complete. Following the requested archive-before-PR sequence, archival is followed by committing the base-spec update, pushing through iris, opening the PR and obtaining green CI. These delivery actions remain in progress at archival time; the PR records their final result.

Production rollout is not complete or implicitly authorized by PR delivery. It remains gated on Aaron's explicit confirmation: install the matching adapter and bundle, deploy a coherent binary/runtime pair, verify effective configuration and both running daemon/supervisor versions, and check fresh Claude/Codex launches. Report any unrestarted or unmanaged old sessions explicitly. This retains the original rollout work as a post-PR approval gate rather than representing an undeployed feature as active.

## Current implementation evidence (2026-12-04)

- Runtime, backend delivery, process cleanup, telemetry and documentation are integrated on this branch. Installation uses the approved Microsoft MCP 0.0.86 / Playwright 1.66.0-alpha-2026-11-18 / Chromium revision 1255 tuple. SDK 1.32.2 and the test dependency update remove the audit findings; the runtime dependency audit reports zero vulnerabilities.
- Isolated CLI fixtures and exact installed-source checks cover Claude 2.1.334 and Codex 0.173.0. Claude's inventory command does not load session plugins; plugin suppression evidence combines exact namespace/policy source checks with configuration and fake-server fixtures, not a live model session.
- Independent review and test-adversary findings were fixed and re-reviewed. An actual SDK-linked regression proves timeout cleanup; a deliberate daemon-cleanup mutation makes the browser-survival test fail. The final native-wrapper review also verified Darwin ABI layouts for arm64 and x86_64 against local SDK headers.
- The intermittent browser identity failure was reproduced without a browser: gopsutil's stack-backed native buffer returned empty executable paths for the still-running test process. Commit `996a6c26` replaces those Darwin reads with typed pointers and pinned buffers, without retries or broader ownership rules. A deterministic regression fails before the fix and passes afterward.
- With the rebuilt integrated helper, the runtime suite passes 54/54, including six disposable live-browser scenarios and ten sequential jobs. Real Session lifecycle tests cover full stop, natural exit, replacement protection and worktree cleanup; a real browser survives isolated daemon cleanup/reconciliation with the same process identity and page state. Attached-browser protection is checked with isolated configuration/identity fixtures; personal browsers were never used as test targets.
- Full `make pre-pr` passed on the integrated code through `882fa6e6`: all Go race suites, 88.0% filtered coverage (65,475 / 74,382 statements), 827/827 workspace tests and 48 runtime unit tests (the six opt-in live tests were separately exercised in the 54/54 run). Build, vet, formatting and lint pass; Go vulnerability scanning reports no reachable findings. Log: `.Codex/worktree/browser-pre-pr.log`.
- Superseded runs exposed inherited Git signing overrides in test fixtures. The shared test environment now removes inherited overrides before callers install their deliberate fixture settings; targeted API/daemon fixture failures and the agent isolation regression pass, and independent re-review is clean. No production signing behavior or unsigned fallback was changed.
- The most recent read-only deployment baseline was daemon and supervisor `c52e6986`, spawn 70 / stream 31. The delivering branch uses spawn 71 / stream 32. This is evidence that rollout is still required, not a claim that this feature is active in existing sessions.
