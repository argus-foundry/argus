## Why

The tutorial (`add-tui-tutorial`) must run real jobs (create tasks, finish and clean them up, start a coordinator that spawns workers) without touching the user's real code. The first-run wizard (`add-argus-init`) also needs a project to offer someone who doesn't want to point Argus at a real repo yet. Today, adding any project means going to Settings → Projects, and there is no safe place to experiment.

## What Changes

- New `internal/playground` package that creates a local-only demo git repository, `argus-tour`, at `~/.argus/playground/argus-tour`. The content is embedded with `go:embed`: a tiny Go module with a small package, one deliberately failing test, a README, and `TOUR.md` listing practice jobs.
- The repo has an initial commit on `main` and **no remote**, so nothing in it can be pushed anywhere.
- The playground is registered as an Argus project named `argus-tour` with a new project field, `playground = true`. Settings shows a "playground" badge for it.
- New CLI: `argus playground create` (idempotent), `argus playground reset` (recreates the repo; refuses while any playground task is running), and `argus playground remove` (removes the playground's tasks, worktrees, project row and directory, after confirmation).
- PR-related actions on playground tasks report "playground has no remote" instead of failing obscurely.
- REST: `POST /api/playground` (create), `DELETE /api/playground`, and a `playground` boolean on project payloads.

## Capabilities

### New Capabilities

- `playground-project`: creation, contents, registration, isolation, reset and removal of the demo project.

### Modified Capabilities

None. Project payloads gain an additive field, specified in the new capability.

## Impact

- New package, embedded assets, `cmd/argus` subcommand, two REST routes, Settings badge, project schema column `playground` (additive).
- Frontend parity: the TUI badge and REST ship now. Web project-list badge and a macOS badge are named follow-ups, `web-playground-badge` and `mac-playground-badge`.
