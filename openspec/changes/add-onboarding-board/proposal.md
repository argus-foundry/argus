## Why

The wizard should stay short. Optional extras, such as Iris for host-side git and GitHub, Playwright MCP for browser testing, `gh` for PR status, phone management over Tailscale, the macOS app, the knowledge base, a second LLM backend, and the resident agent, are worth knowing about but would bloat it. Argus already has a durable, actionable place for "things the human should do later": the Takk board, with `todo`, `action` and `fyi` kinds. Putting these items on the new user's own board advertises the extras where the user already looks for work, and teaches the board at the same time.

## What Changes

- New wizard step, `board.seed`, registered before `finish`, plus `argus init --step board.seed`. It creates a session-less "Getting started" task and seeds that task's board with onboarding items.
- The task is an ordinary task with no worktree and no session. It is never auto-started, it lives in the playground project when one exists and otherwise has no project, and it is archivable like any task. Its board uses the existing task-owned board machinery, created by the daemon on the task's behalf through a new internal seeding call rather than the task's own `hera_board_post`.
- Seeded items are idempotent. Each carries a stable `onboarding_key` in its metadata, so re-running the step adds only missing items and never re-adds one the user resolved or dismissed.
- Item catalog (each added only when it applies):
  - fyi `welcome`: "How this board works", covering keys, kinds, and how to finish items.
  - action `prereq.<check-id>` for each prerequisite left at `fail` or `warn` when the wizard finished, with the fix text.
  - todo `plugin.iris`: try Iris (host git and GitHub for sandboxed agents), with install steps.
  - todo `plugin.playwright`: add Playwright MCP for browser testing, with install steps.
  - todo `tool.gh`: install and sign in to `gh` (only if missing or signed out).
  - todo `bonus.mobile`: manage agents from your phone (enable Remote API, install Tailscale, open the PWA, add a device token).
  - todo `bonus.mac_app`: try the native macOS app.
  - todo `bonus.kb`: turn on the knowledge base with an Obsidian vault.
  - todo `bonus.second_backend`: add a second LLM backend or account (only if one backend was chosen).
  - todo `bonus.resident`: meet the resident agent (only once the knowledge base and Remote API are on).
- The item texts live in an embedded, versioned file, so they can be edited without code changes. A test checks every item renders and fits the board's metadata limits.

## Capabilities

### New Capabilities

- `onboarding-board`: the Getting started task, the seeding call, the item catalog, idempotency, and the wizard step.

### Modified Capabilities

None. The step is registered through the wizard engine's step list. The existing task-owned board requirements in `coordinator-board` are reused unchanged.

## Impact

- `internal/onboarding` (new step), `internal/board` (internal seed function that reuses the task-board creation transaction), embedded item file, and a daemon RPC or REST route the wizard calls (`POST /api/onboarding/board`).
- Depends on `add-argus-init`. Uses the playground (`add-playground-project`) when present.
- Frontend parity: board items render in every client that shows task boards. The TUI and web render them today; macOS task-board rendering follows its existing parity status. No new gap.
