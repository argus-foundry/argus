## Context

Git cannot hold both `refs/heads/argus/x` and `refs/heads/argus/x/y`. Hera branches use the nested form and plain tasks use the flat form, so equal names clash.

## Goals / Non-Goals

**Goals:** a plain task whose name matches a Hera branch namespace starts under a suffixed name.

**Non-Goals:** renaming existing branches, changing Hera namespace resolution, or checking remote-only branches.

## Decisions

- **Check inside the `CreateWorktree` suffix loop.** Every creation path goes through it, and the loop already returns the final name to callers. Checking in the new-task form would miss MCP, REST, and scheduled tasks.
- **Probe with `git for-each-ref` rather than parsing the `cannot lock ref` error.** Error text varies by git version and ref backend; the probe also sees packed refs.
- **Match case-insensitively.** macOS stores loose refs on a case-insensitive filesystem, so `argus/Tokentown` clashes with `argus/tokentown/...` too.
- **Fail open.** If the probe errors, log it and let `git worktree add` report any real problem.

## Risks / Trade-offs

- The task gets a slightly different name than was typed. This matches existing duplicate-name behavior.
- A case-only match is suffixed on case-sensitive filesystems where git would have allowed it. This is harmless.
