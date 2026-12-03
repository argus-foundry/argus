## 1. Storage, ownership, and lifecycle

- [ ] 1.1 Add failing Go tests for first-post transaction rollback, concurrent creation, board ownership, archive races, restoration, deletion, and pruning.
- [ ] 1.2 Add the solo owner schema and transactional creation and lifecycle operations. Audit task archive, team archive, prune, delete, and board mutation entry points.

## 2. Board tools, team isolation, and delivery

- [ ] 2.1 Add failing Go tests for board verbs before creation, worker/freelance errors, task-scope validation, team command and view exclusion, team admission, durable notices, and recovery summaries.
- [ ] 2.2 Wire board and inbox resolution, guard team queries and operations, route solo notices through the existing doorbell, and expose the solo board summary on recovery.

## 3. Decide navigation and attention

- [ ] 3.1 Add failing Go API tests for navigation, names, attention, role-scoped access, and response delivery. Add failing browser tests for Tasks grouping, task-only selection, and desktop and phone navigation.
- [ ] 3.2 Extend the shared navigation and count projection and render the Tasks group on Decide. Verify TUI, web, and macOS team views use only real team data. Bump the service worker version.

## 4. Verification and handoff

- [ ] 4.1 Document the non-obvious ownership and lifecycle invariants. Run Go and browser checks, verify frontend parity, and run the repo's pre-PR gate through iris.
- [ ] 4.2 Archive the change in this branch and validate OpenSpec. Open the PR through iris, monitor CI to green, and report the PR with local and CI checks. Leave merging to the coordinator.
