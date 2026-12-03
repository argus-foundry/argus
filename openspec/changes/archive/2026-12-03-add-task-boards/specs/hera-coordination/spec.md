## MODIFIED Requirements

### Requirement: Caller role resolution from cwd with orchestrator disambiguation

The system SHALL resolve the calling agent's hera role by mapping `cwd` to an argus task (subject to the shared-worktree disambiguation described under the `mcp-server` capability's "Caller identity resolved by id or cwd" requirement), then to that task's eligible live binding and role. Only team bindings participate for team tools. Task board and inbox tools apply the board-specific selection rules. When the task holds exactly one eligible live binding the `orchestrator` argument is optional; when it holds two or more eligible bindings, the tool SHALL return a disambiguation error listing the caller's orchestrator names, and the caller MUST re-call with `orchestrator=<name>`. An unbound task SHALL get an error instructing it to call `hera_join` or `hera_new_orchestrator`.

Binding resolution SHALL key first on the resolved task's `argus_task_id` and, on a miss, fall back to a lookup keyed on the task's `worktree_path` (scoped to the same orchestrator when one is given) — the same key the live-binding uniqueness index is defined on (BUG-059); solo bindings never use this fallback. This closes the gap where a `cwd` resolves to a task whose id has no live binding even though the binding physically rooted at that worktree is live: the worktree-keyed fallback resolves the exact binding an attach `hera_join` would collide with, so a claim now succeeds precisely when an attach would have been rejected. The fallback never rewrites the resolved binding's `argus_task_id` — it only returns the existing binding's identity; reconciling a binding whose own `argus_task_id` has drifted is the separate `hera_rebind` tool.

Derived from: `internal/mcp/hera.go:398` (`resolveCallerRole`), `internal/mcp/hera.go:457` (`liveBindingForOrch`), `internal/mcp/hera.go:478` (`liveBindingForTask`), `internal/mcp/hera.go:494` (`buildHeraAmbiguousError`).

#### Scenario: Single binding resolves without orchestrator

- **WHEN** the caller's task holds exactly one eligible live binding and no `orchestrator` is passed
- **THEN** the role resolves successfully

#### Scenario: Ambiguous binding lists options

- **WHEN** the caller's task holds two or more live bindings and no `orchestrator` is passed
- **THEN** the tool errors with the list of bound orchestrator names to disambiguate

#### Scenario: Unbound task is guided

- **WHEN** the caller's task holds no eligible live binding
- **THEN** the tool errors instructing it to call hera_join or hera_new_orchestrator

#### Scenario: Worktree-keyed fallback resolves a binding the task-keyed lookup missed

- **WHEN** the resolved task's id has no live binding under the given orchestrator, but a live binding for that orchestrator exists at the task's `worktree_path`
- **THEN** the role resolves to that worktree-keyed binding instead of reporting no binding exists

### Requirement: hera_new_orchestrator bootstraps and claims the coordinator role

The system SHALL, on `hera_new_orchestrator`, create (or idempotently fetch) the named team orchestrator, then transactionally create a coordinator role bound to the calling task's worktree, persisting the caller's argus project on the role. It SHALL reject the call when the calling task already holds a live binding under that (target) orchestrator, directing the caller to `hera_join`. It SHALL ALSO reject the call when a live binding already occupies the caller's `worktree_path` under that orchestrator even if the task-keyed check above found nothing — a reused worktree path can leave the caller's cwd resolving to a task whose id has no binding while the physical worktree does (BUG-059) — directing the caller to `hera_join` to claim it, or `hera_rebind` when that existing binding's `argus_task_id` differs from the caller's resolved task. It SHALL ALSO reject the call — before creating or fetching the orchestrator, so no orphan orchestrator is left behind — when the calling task already holds a live **coordinator**-kind team binding under a DIFFERENT orchestrator: a coordinator dispatches work with `hera_spawn_worker` (whose `project=` targets any repo) and MUST NOT bind its own session as a second coordinator of another orchestrator, so the rejection error SHALL direct the caller to spawn a worker, or — for genuine multi-project/multi-phase decomposition — to use the worker-promotion pattern or a `kind=subcoord` plan node. A caller re-calling for the SAME orchestrator it already coordinates falls through to the target-orchestrator rejection above (the `hera_join` guidance); a caller holding only worker/freelance bindings (worker self-promotion) or no team binding at all (fresh bootstrap, including a solo board owner) SHALL be allowed to proceed. It SHALL mirror the role to the `task_meta` "hera" namespace best-effort (a mirror failure never undoes local state). Required args: `cwd`, `name`, `coordinator_role_name`.

Derived from: `internal/mcp/hera.go:511` (`toolHeraNewOrchestrator`).

#### Scenario: First call creates orchestrator + coordinator binding

- **WHEN** a task with no binding under orchestrator X calls hera_new_orchestrator(name=X)
- **THEN** orchestrator X exists, a coordinator role bound to the caller is created, and the binding id is returned

#### Scenario: Re-bootstrap under an already-bound orchestrator is rejected

- **WHEN** the caller already holds a live binding under the target orchestrator
- **THEN** the tool errors and directs the caller to hera_join

#### Scenario: A coordinator cannot create another orchestrator on its own session

- **WHEN** a task that already holds a live coordinator binding under orchestrator A calls hera_new_orchestrator(name=B) for a different orchestrator B
- **THEN** the tool errors, no orchestrator B and no second coordinator binding are created on that task, and the error directs the caller to hera_spawn_worker (or a kind=subcoord plan node for a real sub-team)

#### Scenario: Worker self-promotion to sub-coordinator is still allowed

- **WHEN** a task holding only a live worker binding calls hera_new_orchestrator(name=B)
- **THEN** orchestrator B and a coordinator role bound to the caller are created (the worker-promotion pattern succeeds)

#### Scenario: A worktree collision under a drifted task id is rejected with an actionable message

- **WHEN** the caller's `worktree_path` already holds a live binding under the target orchestrator whose `argus_task_id` differs from the caller's resolved task id
- **THEN** the tool errors directing the caller to `hera_join` to claim it (or `hera_rebind` to reconcile the drift) instead of the role+binding insert surfacing a raw uniqueness-constraint error

## ADDED Requirements

### Requirement: Solo board bindings are separate from team membership

A solo orchestrator SHALL own exactly one board role bound only to its owner task. It SHALL be absent from Hera rails and team trees in the TUI, web, and macOS, and from team reads and mutation target lookups. The binding SHALL grant board and board inbox access only. It SHALL NOT grant coordinator powers or count as a team binding for existing team, archive, or pruning predicates. The board SHALL remain reachable through Decide.

#### Scenario: Caller has a board but no team

- **WHEN** the solo board owner calls a team-only tool or another caller explicitly targets the solo orchestrator through team operations
- **THEN** the request is refused under team authorization without changing any team or task state

#### Scenario: Task owner joins as a worker or freelancer

- **WHEN** a solo board owner is attached to a worker or freelance role
- **THEN** the original board, history, and pending notices remain under the task, and ordinary team tool resolution ignores the solo binding

#### Scenario: Select the correct board and inbox

- **WHEN** a task holds both solo and team bindings
- **THEN** the board and inbox tools default to existing team resolution and accept explicit `scope=task` to access the solo board or inbox, with `orchestrator` and `scope=task` mutually exclusive

#### Scenario: Born-bound worker

- **WHEN** a team coordinator spawns a new worker task
- **THEN** the new task receives its normal team role and no inherited or implicitly created solo board

#### Scenario: Team archive predicates

- **WHEN** a worker with a solo board is archived through a team
- **THEN** the solo board is cleaned up with the task without contributing sub-coordinator blockers or FYI forwarding, and real team predicates retain their normal behavior

### Requirement: Coordinator promotion preserves the task board

Successful `hera_new_orchestrator` for a solo board owner SHALL promote that board's role and live binding to the new team coordinator in one transaction, subject to existing team admission and backend checks. It SHALL preserve board, item, receipt, and message identities and states. The promoted board SHALL be the coordinator board and follow normal coordinator lifecycle and authorization. A failed promotion SHALL leave the board and team state unchanged.

#### Scenario: Promotion carries the existing board into Hera

- **WHEN** an eligible task with a solo board succeeds in becoming a coordinator
- **THEN** the same role ID and item IDs identify the coordinator board, with all open, deferred, and resolved items and response receipts intact

#### Scenario: Previously delivered notice remains readable

- **WHEN** an agent follows a task-scoped board doorbell after the task becomes a coordinator
- **THEN** the same unread reply remains available to that task through the inbox, and a task-scoped acknowledgment still works

#### Scenario: Promotion refused

- **WHEN** a solo board owner requests promotion with a backend, role, name, or worktree conflict that would prevent it from becoming a coordinator
- **THEN** the call creates no team and leaves the solo board, binding, items, and inbox intact
