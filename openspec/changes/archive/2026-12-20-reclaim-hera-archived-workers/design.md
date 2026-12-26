## Context

`hera_archive` already commits archive state before requesting session stop. The Cleanup popup uses cached merge evidence and an explicitly global prune action. Coordinator cleanup needs fresh evidence and a narrower ownership check.

## Goals / Non-goals

- A successful named archive attempts reclaim for that role. A role-less call also revisits archived workers and freelancers in the caller's orchestrator subtree.
- Dry runs and forced archives perform no reclaim. The TUI, web, and macOS use their existing API contracts and observe the resulting task lifecycle through existing events.

## Decisions

- Select candidates from archived roles and their durable archive records. Recheck that the latest archive still belongs to the authorized subtree. A task shared with another live role and pinned or resident tasks stay in place. The restorable binding on the archived role ends in the same transaction that prunes the task after Git reclaim.
- Reuse the merge-safety classifier, require evidence for the actual branch tips being removed, and require clean Git state. Inferred safety needs proof that the worker tip is included in the verified landed tip. A handed-off record needs a recorded merge before reclaim.
- Run reclaim after the archive transaction. Use the existing session and binding admission locks and the owner's retired-session confirmation, then use the existing guarded Git reclaim path. An unsettled session or uncertain Git state defers reclaim to a later coordinator sweep.
- Report reclaimed and deferred candidates independently of archive results. Bound sweep work and keep failures isolated by candidate. Keep Hera archive history available.

## Risks / Trade-offs

- A session stop may outlast the archive call. The next sweep retries cleanup after retirement.
- Cached SAFE verdicts can outlive changes to a branch. Fresh classification and tip checks guard automatic deletion.
- Git removal can fail partway. Completed archive state survives and later sweeps retry remaining reclaim work.
