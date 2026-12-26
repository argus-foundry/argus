## 1. Confirm the deployment contract

- [ ] 1.1 Obtain approval for the proposal and confirm the archive order with `fix-backend-usage-routing`. Reconcile its overlapping requirements as described in the design.

## 2. Preserve the quota evidence

- [ ] 2.1 Write failing tests for weekly identity surviving a fuller five-hour window, daemon snapshot transfer, last-known recall, independent expiry, and old snapshots without weekly identity.
- [ ] 2.2 Write Codex fixtures for both window durations in either slot, missing reset, expired windows, depleted usage, and ambiguous PTY output.
- [ ] 2.3 Carry independently valid windows into a single chooser snapshot. Retain measurement ages and keep the legacy and Pi input projections compatible.

## 3. Rank and apply the route

- [ ] 3.1 Write failing tests for reset order, close and exact ties, missing reset or reading, unreadable and excluded accounts, process-local burst reservations, and the prospective saturation guard.
- [ ] 3.2 Add reset-aware ranking with the existing account and backend filters and spawn ledger. Verify ordered/headroom behavior and parity across legacy modes.
- [ ] 3.3 Add preview and creation tests for a quota block, a healthy unknown fallback, allowed cross-backend fallback, account pins, and ordinary default fallback when no tiers apply. Verify rejection has no side effects and failed starts release reservations.
- [ ] 3.4 Propagate no-route through launch and preview. Log selection, fallback and quota blocks through existing daemon and TUI logging. Verify a fresh Pi session still evaluates its model policy after tier choice, and resident ordering and same-session resumes follow their existing paths.

## 4. Configure and surface the result

- [ ] 4.1 Write failing config and Settings tests for all three values, TOML precedence independent of tier-list source, reload, and invalid-value behavior. Add the local Settings control and persistence.
- [ ] 4.2 Verify preview and creation feedback in the local and remote TUI, web and macOS. Cover an HTTP 422 after a successful preview, exercise the normal launch path in each surface, and bump the service worker version if packaged shell assets change.
- [ ] 4.3 Update README Reference and the usage routing gotchas with reset selection, threshold spillover, Settings precedence and the live-session limit.

## 5. Verify and archive

- [ ] 5.1 Run `openspec validate add-soonest-reset-routing --strict`, `make pre-pr`, and `make mac-test` before opening a PR.
- [ ] 5.2 Archive this change in the implementation PR before merge, keeping the resulting base specs consistent with the predecessor change.
