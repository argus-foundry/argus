## 1. Regression tests

- [x] 1.1 Reproduce the clash with a real git repository, and cover packed refs, case differences, a clashing suffix, a similar name that does not clash, and a failed check.

## 2. Implementation

- [x] 2.1 Skip clashing candidates in the `CreateWorktree` suffix loop, with logging, and update its doc comment.

## 3. Verification and delivery

- [x] 3.1 Update the worktree gotchas and knowledge index.
- [ ] 3.2 Run `make pre-pr`.
- [ ] 3.3 Archive the change into the base specs in this PR.
