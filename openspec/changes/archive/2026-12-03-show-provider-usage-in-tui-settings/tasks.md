## Implementation

- [x] Share cache-only snapshot construction with the existing REST usage handler without changing its response contract; expose the same data through a bounded, reconnect-capable daemon RPC for the local TUI.
- [x] Add the remote TUI adapter for the existing authenticated usage endpoint.
- [x] Add the Settings category, off-thread reads and UI-thread result publication; log success, failure and skipped stale results through uxlog.
- [x] Test the snapshot transports, missing/partial/zero/depleted/reset readings, and Settings navigation plus async refresh using a simulation screen. Use isolated fixtures with no live daemon or provider calls.
- [x] Update the Settings usage documentation and gotchas. Run targeted tests and the repo test suite, reporting any gate failures separately.
- [x] Merge the delta into the base spec and archive this change in the same PR.
