## 1. Coordinator reclaim

- [x] 1.1 Add failing tests for scoped archive sweeps, retry after handoff, dirty or unmerged work, session retirement, and dry-run and force behavior.
- [x] 1.2 Wire safe reclaim through the archive tool using durable scope, positive merge evidence, and the existing reclaim protections.
- [x] 1.3 Update coordinator prompts, the builtin Hera skill, README reference, and gotcha notes. Verify frontend parity through the existing lifecycle and APIs.

## 2. Verification and delivery

- [x] 2.1 Run targeted tests and validate the OpenSpec change.
- [x] 2.2 Archive the change in the same branch and verify with `make pre-pr`.
