## Why

Hera coordinators need a durable view of the work they manage so they can resume after losing context. Aaron needs to see which stories are ready to release, which are moving, and what each stalled story is waiting on without opening worker sessions or reconstructing the plan DAG.

## What changes

- Add a coordinator-owned `task` board item and a Tasks tab in the TUI and web board, including Decide. Replace the TUI's All tab with Tasks in the existing strip.
- Show the coordinator's judgment alongside live worker, plan and PR/CI evidence. Give every blocked task a named reason and a short explanation.
- Let the coordinator explicitly approve release readiness for a tracked PR with verified absent checks. Show that override on the task.
- Add a Show finished toggle in both Tasks tabs for Done and Dropped outcomes and their notes.
- Keep Tasks quiet even when a task is blocked on Aaron. Use a separate Action or Decision when Aaron needs an attention cue.
- Redefine Todos as Aaron-owned follow-ups, including choices he can revisit later. Carry team work in Tasks and update coordinator guidance and recovery context.

## Capabilities

### Modified capabilities

- `coordinator-board` gains durable task records, reconciliation, quiet presentation, and revised Todo and recovery guidance.
- `hera-view` replaces All with Tasks and directs attention jumps to the target item's own tab.
- `board-decision-page` gains read-only Tasks cards and launch focus.
- `rest-api` exposes task state and counts through existing scoped board reads.
- `task-recycle` includes Tasks in the resident coordinator's separate recycle seed.
- `bounce-recovery` includes Tasks in the coordinator's restart recovery note.
- `hera-auto-archive` includes unsettled Tasks in the normal sub-coordinator archive guard.

## Impact

Board persistence and read projections, Hera MCP tools and builtin skills, coordinator startup and recycle context, PR observation, authenticated REST and board refresh, the TUI tab strip and the web Decide page.

## Non-goals

- **Native macOS Hera Tasks parity** is a named follow-up. This change covers the TUI and web SPA, including Decide.
- Existing Todos retain their IDs, kind and history. Coordinators can review older entries individually.
- Plan-DAG gating, PR merge and release workflows, and Things 3 are outside this change.
