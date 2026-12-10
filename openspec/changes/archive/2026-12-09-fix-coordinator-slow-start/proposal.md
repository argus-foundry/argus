## Why

Since Dec 2 every new coordinator created from the TUI (`n` on the Projects tab) turns into a plain task. The client waits 2 seconds for the session start to be confirmed. With `[git] agent_commit_signing = "agent-key"` on, every launch first runs an uncached `op read` of the agent public key over the network, which takes about 2–2.5 seconds. The wait times out (an "ambiguous" start), and `SpawnHeraCoordinator` then deletes the orchestrator, along with its coordinator role and binding. The session still starts in the background, but it is left as a plain task with no team. Supervisor logs show launch latency rose from about 0.05s to about 2s at the moment config.toml was reloaded (Dec 2 16:54). The macOS upgrade on Dec 8 is unrelated.

## What Changes

- Launch-time agent public key: keep the last successfully resolved public key per reference in the launching process and use it immediately. Refresh it in the background (one at a time, at most once a minute) so a key rotated behind the same reference still reaches new sessions, at most one launch later. The first launch after a process starts still resolves synchronously, and failures are never cached. The private key path is unchanged.
- Coordinator spawn on an ambiguous start: keep the orchestrator, coordinator role and binding instead of deleting them. Report the spawn as created with its start still unconfirmed. The TUI resolves the pending row to the real orchestrator and shows a notice, not an error. The REST create returns 201 with `start_pending: true`.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `agent-git-policy`: the launch-time public key is reused, with a background refresh.
- `hera-view`: creating a new root coordinator keeps the team when the session start is unconfirmed.

## Impact

- Code: `internal/agent/git_policy.go` (public key cache), `internal/agent/hera_spawn.go` (`SpawnHeraCoordinator` ambiguous branch, `StartPending` result field), `internal/tui/heraactions.go`, `internal/api/hera_create.go`.
- REST: additive `start_pending` boolean on `POST /api/hera/orchestrators`. Web and macOS ignore the field and still see the created orchestrator (parity: no client change needed).
- Out of scope (pre-existing, known gap from fix-ambiguous-start-timeout-unwind): a task whose start was ambiguous stays `pending` in the DB even after its session starts.
