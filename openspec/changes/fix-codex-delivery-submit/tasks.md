## 1. Typing into Codex

- [ ] 1.1 Failing notifier tests: bracketed bytes for Codex, unchanged bytes for other families, escape bytes removed
- [ ] 1.2 Add the `agent.Family` field and set it for Codex; wire a per-task lookup into the daemon and in-process notifiers
- [ ] 1.3 Wrap the delivery text

## 2. Confirming the submit

- [ ] 2.1 Failing renderer tests using a trimmed, sanitised Codex recording: message stuck in box, message in history, empty box
- [ ] 2.2 Add the Codex input-box reader to `ScreenRenderer`
- [ ] 2.3 Failing notifier tests: Enter became a newline, retry succeeds, attempt limit, text already in the box, text never seen
- [ ] 2.4 Use the reader for acknowledgment and for Enter-only retries, with `[notify]` logs that never include box text

## 3. Ship

- [ ] 3.1 Re-record the supervisor surface digest without a version bump
- [ ] 3.2 Update `gotchas/messaging.md` and `backends.md`
- [ ] 3.3 Re-run the real-Codex paste check through the notifier's own byte sequence
- [ ] 3.4 `make pre-pr`, archive the change, open the PR
