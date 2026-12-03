## Context

`GET /api/config` returns the daemon's load error as `ConfigFileError`.

## Goals

Keep the warning visible during normal navigation and refresh it while the client remains open.

## Decisions

- Fetch the existing config snapshot on web refreshes and native startup, reload, and fallback polls.
- Treat errors as plain text in both clients. Apply only successful reads so a transient connection failure preserves a known rejection.
- Place the warning in the web header and terminal detail, and above the native split view.

## Risks and tradeoffs

- A client clears the warning after its next successful config read. Poll cadence governs how quickly a repaired file is reflected.
