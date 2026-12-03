## Context

The task board already owns right-rail layout and a focus-aware cell-animation timer. Argus can locate the recorded Claude transcript and open a validated Codex rollout through its usage reader.

## Goals / Non-Goals

**Goals:** Show the agent's live plan with the approved board styling and a persisted trial toggle.

**Non-Goals:** Remote TUI, web checklist and macOS checklist parity are follow-ups. This change uses local transcripts and adds no REST surface.

## Decisions

- Read the active task transcript off the UI thread on the existing refresh cadence. Reuse the backend's account-aware locator and consume complete JSONL records incrementally.
- Read Claude snapshot and task-list calls, and the latest Codex plan. Use the timestamp at which the displayed step entered progress.
- The first open, undeferred decision or blocking action on the task board explains the wait only while a step is in progress.
- Keep the completed-step fold in memory per task. Route Enter through checklist focus so the terminal keeps its ordinary Enter behavior.
- Share the board animation timer and repaint only the current marker and meter cell on animation frames.

## Risks / Trade-offs

- Plan updates depend on records emitted by each backend. Missing, unsupported, and empty lists leave the rail unchanged.
