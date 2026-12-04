## Board service

- **Merge and tag the Takk release before bumping Argus.** Run `make takk-bump VERSION=vX.Y.Z`, verify the pin with `go list -m github.com/argus-foundry/takk`, and review the `go.mod` and `go.sum` diff. Keep temporary `replace` directives out of the commit.

- **Verify both the embedded assets and the upgrade path on a disposable store.** Run `go test ./internal/daemon -run TestEmbeddedBoardLifecycle` to check the embedded Decide page and JavaScript and exercise bootstrap, writes and restart. For a release with asset changes, compare the assets served by the new binary with the tagged Takk sources. For schema changes, seed a temporary store using the previous tag, open that same store with the new build, and verify that the seeded boards and items are readable through the Takk client. Run `make pre-pr` before pushing.

- **The daemon singleton owns the embedded listener and store.** Argus binds IPv4 loopback, publishes the actual bound address after bootstrap, and drains HTTP before closing Takk and releasing the singleton lock. An independent `takk serve` uses its own data directory and port. An external `[board] url` disables local hosting.

- **Reuse `argus.token` across starts and keep it at mode 0600.** Takk validates the saved administrator token on bootstrap. The endpoint document only carries the listener URL and human identity. Read them through `internal/board/takkconn`, and keep the administrator credential out of logs, browser sessions and URLs.
