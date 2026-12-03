## 1. P0 — Delphi core, REST and MCP

- [ ] 1.1 Check trademark and naming collisions before creating the public `argus-foundry/delphi` repository. Define Delphi's versioned contract and conformance fixtures drawn from Argus's existing board and Decide specs.
- [ ] 1.2 Implement persisted board ownership, manual overrides, scoped credentials, and versioned type definitions with purpose descriptions discoverable through REST and MCP. Exercise cross-board denial and an installation with seven types.
- [ ] 1.3 Implement revision-checked item operations, response batches, receipts, transactional notices and cursor-based replay. Cover stale responses, idempotency, restart and retention gaps.
- [ ] 1.4 Implement agent MCP access and the generic hosted human board with scoped tickets, type-driven fields and inline response controls. Test browser auth boundaries, safe rendering and default plus custom types.
- [ ] 1.5 Verify that the single `delphi` Go binary starts on the user's machine with local SQLite and serves REST, MCP, and `/decide`. Document the versioned contract, operator setup, and health checks.

## 2. P1 — Claude Code plugin and mod

- [ ] 2.1 Build and install a fake-data Claude mod prototype for review of the counts band, inline pane and answer controls, including narrow terminals.
- [ ] 2.2 Connect the approved mod to hosted Delphi and package MCP configuration, skills, and board commands in the `delphi` plugin. Verify fresh install and hosted connectivity.
- [ ] 2.3 Implement idle wake and polling with safe composer gating, backoff, boot fencing and durable inbox catch-up. Exercise hot reload, busy/typed-input states and reconnect.
- [ ] 2.4 Validate the `argus-foundry/delphi` marketplace, including behavior with Thanx managed plugins. Prepare the plugin release in that repository.

## 3. P2 — standalone trials and release

- [ ] 3.1 Package and document MCP pull for manually launched Codex and other agents through the bundled skill and supported host hooks. Verify turn-end and on-demand checks and document the next-pull behavior.
- [ ] 3.2 Trial the standalone hosted browser, REST, generic MCP, Claude plugin/mod and manual Codex paths. Compare ownership modes and manual overrides. Choose the default installation and credential setup from the trial.
- [ ] 3.3 Release standalone Delphi and its plugin marketplace from `argus-foundry/delphi`. Review trial results before starting the Argus integration plan.

## 4. P3 — Argus integration and cutover planning

- [ ] 4.1 Open a separate Argus cutover plan after standalone trials. Inventory direct board access and scope the daemon REST adapter, role/task mapping, durable notice handoff and rollout.
- [ ] 4.2 Plan Task evidence, resident approval projection and archive/recovery work against the deltas. Include tests for notice replay, exact one-time grants, concurrent first posts, FYI forwarding and handed-off PR reconciliation.
- [ ] 4.3 Plan parity checks across TUI, web/PWA and macOS, including task and coordinator boards, visibility and rail counts, drafts, annotations, receipts, partial retries, history and approval behavior where exposed.
- [ ] 4.4 Choose the migration installation and retention period in the cutover plan. Specify export/import rehearsal, accepted rollback boundary and legacy storage retirement. Archive the Argus deltas with the implementation that activates their contract.

## 5. Optional follow-up after V1

Evaluate an opt-in `codex exec resume` adapter for unattended sessions, with an exclusive thread ownership check and a pull fallback. Evaluate an app-server launcher separately if the product takes on agent launch and management. Both follow-ups can be evaluated independently after V1.

Plan shared and multi-user hosting as a later phase after validating the local single-user release.
