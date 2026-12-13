## 1. Owner task and seeding

- [ ] 1.1 Create the session-less Getting started task (no worktree, never auto-started, in the playground project when present); tests
- [ ] 1.2 Internal `board.SeedTaskBoard(taskID, items)` reusing the task-board creation transaction; concurrency test against a racing seed
- [ ] 1.3 Idempotency by `onboarding_key` across resolved and dismissed items; tests

## 2. Items

- [ ] 2.1 Embedded versioned item file with applicability predicates (prereq results, chosen backends, settings state)
- [ ] 2.2 Render test for every item within board metadata limits

## 3. Wizard and API

- [ ] 3.1 `POST /api/onboarding/board` and the daemon RPC; httptest
- [ ] 3.2 `board.seed` step registered before `finish`; skipped with a warning when the daemon is unreachable; fake-UI tests

## 4. Wrap-up

- [ ] 4.1 uxlog and slog `[onboarding] seeded N items (skipped M existing)`
- [ ] 4.2 README Reference REST row; gotcha on D2
- [ ] 4.3 `make pre-pr` green; archive the change in the same PR
