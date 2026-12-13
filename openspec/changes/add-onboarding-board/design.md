## Context

Today a board exists only for a coordinator, or for an ordinary task after that task's agent first calls `hera_board_post` (the "Task-owned board creation" requirement in `coordinator-board`). A brand-new user has neither. The seeding call reuses the same atomic transaction (solo orchestrator, coordinator-kind role, live owner binding, first item) and invokes it from the daemon for a task that has no agent.

## Goals / Non-Goals

**Goals:**

- The user sees a board with useful next steps right after setup, in the same UI used for real coordinator work.
- Items are never duplicated and never resurrected after the user resolves them.

**Non-Goals:**

- A new board type or a personal, non-task board. That would add a fourth owner model to Takk identity mapping.
- Automatically doing any of the extras. Items describe them; the user acts.

## Decisions

- **D1: a session-less owner task.** The board needs an owner, and an ordinary task is the cheapest owner the model already supports. "Session-less" reuses the resident's precedent of a task row with no worktree, but this task is a normal, listed and archivable task. Its detail pane says "This task holds your Getting started board; archive it when you're done."
- **D2: idempotency by metadata key, not by title.** Board list results already return metadata. Seeding reads every item, including resolved and dismissed ones, and skips any key it finds.
- **D3: the wizard calls the daemon.** Board writes go through Takk, which only the daemon talks to, so the CLI wizard calls `POST /api/onboarding/board` (or the matching daemon RPC when the REST API is off). If the daemon is unreachable, the step is skipped with a warning and can be re-run with `--step board.seed`.
- **D4: open question for Aaron, designed around the recommendation.** Should the owner task sit in the playground project or be project-less? Recommendation: playground when it exists, otherwise project-less, which is what the spec says.

## Risks / Trade-offs

- [Seeding the board without an agent attached means nobody is listening for answers] → Only `todo`, `action` and `fyi` kinds are seeded; none need an agent reply.
- [Users who skip setup never see the board] → The palette's "Run setup" and `argus init --step board.seed` reach it at any time.
