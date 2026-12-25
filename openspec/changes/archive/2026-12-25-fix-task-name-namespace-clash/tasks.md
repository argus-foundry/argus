## 1. Regression tests

- [x] 1.1 Reproduce the clash with a real git repository, and cover packed refs, case differences, a clashing suffix, a similar name that does not clash, and a failed check.

## 2. Implementation

- [x] 2.1 Skip clashing candidates in the `CreateWorktree` suffix loop, with logging, and update its doc comment.

## 3. Verification and delivery

- [x] 3.1 Update the worktree gotchas and knowledge index.
- [x] 3.2 Run `make pre-pr`.
- [x] 3.3 Archive the change into the base specs in this PR.

## Validation results

- Build, vet, formatting, lint, and workspace tests pass.
- `vuln` reports only Go 1.26.11 standard-library findings; none remain with Go 1.26.12.
- Two full race runs on a heavily loaded host each had one unrelated timing failure (`TestUntrackedDiffTextconvRawInput`, then `TestWorktreeWatcher`). Every other package passed in the second run, and `internal/api` then passed in full by itself. Combined filtered coverage is 88.2% (88% gate).
