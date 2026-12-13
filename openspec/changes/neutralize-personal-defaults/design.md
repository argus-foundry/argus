## Context

The project policy allows breaking changes for its single user: no back-compat shims, and a one-off script for data moves. The only real migration is the launchd job, because a stale job keeps running the daemon under the old label and would compete with the new one.

## Goals / Non-Goals

**Goals:**

- A fresh install shows no personal names, paths or secret names.
- Aaron's setup keeps working after he adds his overrides to config.toml.

**Non-Goals:**

- Renaming the Go module path (still `github.com/drn/argus`), which is invisible to users.
- Choosing a default permission mode. It stays `bypass-active`; the wizard (`add-argus-init`) asks about it explicitly.

## Decisions

- **D1: derive the name at runtime and store nothing.** An empty stored value means "derive", so the wizard can write an explicit name and a user who never runs it still sees their own name. `id -F` is tried first because it is the macOS display name; git `user.name` covers other setups.
- **D2: a reverse-DNS label under a domain the project controls.** `io.github.argus-foundry` matches the GitHub org.
- **D3: migration runs inside install, not at daemon start.** Only `argus daemon install` touches launchd. `argus doctor` warns when the legacy plist exists (check `launchd.legacy_label`, added to the prereq catalog by this change), with the fix `argus daemon install`.

## Risks / Trade-offs

- [Aaron's cross-vendor reviewer loses `OPENAI_API_KEY`] → The PR body lists the `[backends.codex] env_vars` override to add. Note the partial-override zeroing gotcha: list every field of the backend.
- [Booting out the old job kills the running daemon] → Install already restarts the daemon. Agents survive because the supervisor owns the PTYs.
