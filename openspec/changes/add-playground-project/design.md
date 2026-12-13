## Context

Projects are rows with a name, path, base branch and backend. Worktrees for every project are created under `~/.argus/worktrees/<project>/<task>`, so the playground uses the normal task machinery unchanged. Isolation comes from where the repository lives and from it having no remote, not from a special code path.

## Goals / Non-Goals

**Goals:**

- One command, or one wizard step, produces a ready-to-use practice project.
- A practice job can never modify a repository the user cares about or push anywhere.
- Reset gives a clean slate for re-running the tutorial.

**Non-Goals:**

- Templates in several languages. Go is used because installing Argus already needed Go; if Go is missing, the practice jobs still work as text edits.
- Hosting a remote for PR practice. The tutorial teaches the PR keys by description only.

## Decisions

- **D1: the location is under `~/.argus/playground/`.** The directory is inside Argus's data directory, so sandbox write rules already cover it and uninstalling Argus cleans it up.
- **D2: the failing test is the first practice job.** "Make `go test ./...` pass" gives a short, cheap, verifiable agent task. `TOUR.md` lists three more: add a flag, write docs, and split a file, which feeds the coordinator lesson with parallel workers.
- **D3: the playground commit uses a fixed author** (`Argus Tour <tour@argus.invalid>`) and `commit.gpgsign=false` in the repo's local config. Creation must never trigger the user's signing agent (see the gpg-signing gotcha).
- **D4: reset is refused while a playground task is running.** Otherwise it would delete the worktrees' shared object store from under running agents. Remove first stops the tasks, through the normal delete path, after confirmation.

## Risks / Trade-offs

- [A user registers their own repo under the name `argus-tour`] → Create detects a name clash with a non-playground project and picks `argus-tour-2`, the same as task-name auto-suffixing.
- [Signing agent prompts during creation] → D3.
