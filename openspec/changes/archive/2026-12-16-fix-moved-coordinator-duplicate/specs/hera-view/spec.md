## MODIFIED Requirements

### Requirement: Rail nests sub-orchestrators under their bridging worker row (area 1)

The system SHALL build the rail as a nested tree of display rows from the read-only model. Each root orchestrator (one with no bridging parent in the rendered set) renders at depth 0; an expanded orchestrator's directly-bound roles render at `depth+1`; and a sub-orchestrator renders indented beneath the row that bridges it, recursively. There are two nesting shapes:

- **Worker-bridged child:** when a parent WORKER row's bridge task equals the child's coordinator bridge task, the child's workers nest one level beneath that worker row (the worker row IS the child's coordinator surrogate — no separate child header).
- **Coordinator-spawned child:** when the parent's COORDINATOR is also the child's coordinator (the shared-coordinator shape — there is no worker row to host it), the child nests as its OWN collapsible sub-orchestrator header directly under the parent, at the worker depth, recursively.

Nesting consumes the corrected subtree (see "Multi-binding bridge keys off the latest binding"). A visited-orchestrator (`placed`) set guards cycles so each orchestrator is placed at most once. An archived sub-orchestrator reached through a bridge renders dimmed in place (it is NOT dropped from its parent's subtree, distinct from the bottom Archive section which lists archived ROOT orchestrators).

An archived WORKER that bridges a not-yet-placed child renders in place (its row dimmed) rather than being hoisted into the per-coordinator Archive expando, so its child sub-team still nests — a done sub-coordinator must not strand its live subtree at the top level. Only archived LEAF workers (bridging no unplaced child) fold into the expando. The archived bridging worker's ROW dims, but its child subtree dims only from inherited dim or the child's own archived state (an active child under an archived bridging worker stays normal).

The Projects rail and web Projects tree SHALL render a worker-bridged orchestrator at its canonical parent role even when the child still has its former root pin. Its stored pin SHALL apply again if it becomes a root. A pinned root orchestrator renders in the Pinned section. A pinned team whose bridge chain cycles without reaching a root retains its pinned entry point. After the root pass, a safety sweep places any active orchestrator left unplaced by a pure bridge cycle as a top-level root, so a cycle-orphaned orchestrator never vanishes from the rail.

Derived from: `internal/tui/hera/rail.go` (`buildRows`, `appendOrch`, `appendOrchWorkers`, `appendWorkerRow`, `workerBridgeChild`), `internal/tui/hera/model.go` (`coordBridgeChildren`), `docs/OLD-RAIL-SNAPSHOT.md` (target layout: 6 roots / 19 nested).

#### Scenario: Sub-orchestrator nests under its bridging worker

- **WHEN** worker task `T` under orchestrator P is also the coordinator (bridge task) of child orchestrator C
- **THEN** C renders indented beneath P's worker row for `T`, and C is not also rendered as a top-level root

#### Scenario: Cycle is placed once

- **WHEN** two orchestrators bridge each other (a cycle)
- **THEN** the visited-set places each orchestrator exactly once and the rail build terminates

#### Scenario: Pure-cycle orphan still surfaces as a root

- **WHEN** every orchestrator in a bridge cycle is consumed (bridged by another) so none qualifies as a root
- **THEN** the safety sweep renders the unplaced orchestrators as top-level roots — nothing vanishes from the rail

#### Scenario: Previously pinned coordinator is re-parented

- **WHEN** an operator re-parents a pinned coordinator through `J`, or the roster already contains that parent bridge and a stored root pin
- **THEN** the TUI and web Projects trees show the moved coordinator once at its bridging worker row and its agents beneath it when expanded
- **AND** collapsing the parent keeps the team inside that fold
- **AND** detaching the coordinator restores its pinned root placement

#### Scenario: Pinned orchestrator stays top-level when bridged

- **WHEN** a pinned orchestrator belongs to a bridge cycle with no reachable root
- **THEN** it remains a top-level entry point in the Pinned section

#### Scenario: Archived bridge renders dimmed in place

- **WHEN** a sub-orchestrator reached through a bridge is archived
- **THEN** it renders nested under its parent in the dimmed style rather than being dropped or hoisted to the bottom Archive section

#### Scenario: Coordinator-spawned sub-team nests as a sub-header

- **WHEN** the parent's coordinator is also the child's coordinator (no worker row bridges the child)
- **THEN** the child renders as its own collapsible sub-orchestrator header indented under the parent, foldable with Space, and not as a top-level root

#### Scenario: Archived bridging worker nests its live child in place

- **WHEN** a parent worker is archived but still bridges a not-yet-placed (live) child orchestrator
- **THEN** the worker row renders in place dimmed (not hoisted into the Archive expando) and its child nests beneath it, with the live child subtree rendered in the normal (non-dimmed) style

#### Scenario: Archived leaf worker folds into the expando

- **WHEN** an archived worker bridges no unplaced child orchestrator
- **THEN** it still folds into the per-coordinator `Archive (N)` expando rather than rendering in place
