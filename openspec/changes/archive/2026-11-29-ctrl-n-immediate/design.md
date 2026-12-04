## Context

Tasks and Hera explicit actions already enter `kickRerenderCore` directly with `forced=true`, bypassing Hera's 300ms bind dwell and attach cache. The shared decision still defers busy sessions, prompts, drafts and scrolled panes. Tasks retries wait for the 1s tick, a clear dwell and a 10s cooldown; Hera explicit requests do not retry automatically.

## Goals / Non-goals

**Goals:**

- Explicit repair starts without automatic timing or scroll-position holds.
- Keep the daemon's remote-TUI decision consistent with the local TUI.

**Non-goals:**

- Change automatic rerenders or their debounce/backoff.
- Add web/macOS explicit rerender controls; named follow-up: `web-macos-explicit-rerender-controls`.
- Remove process identity, resumable transcript, in-flight restart, resident ownership or graduation protections.

## Decisions

- Treat a forced scroll hold as user consent to lose their reading position. Carry the forced flag through REST so a remote owner applies the same rule.
- Share a bounded explicit-request queue across Tasks and Hera. Retry at the visible pane's current width on each UI tick, without the automatic clear dwell or backoff; retain the first request timestamp for expiry and drop requests when graduation takes ownership.
- Aaron approved a three-second double-press override for busy/prompt/draft gates and an unconditional width repair for explicit requests. Track the last explicit pane/process invocation separately from the safe retry queue; retries never count as presses, and consuming an override clears its confirmation arm.
- Carry the deliberate override to a remote owner as `rerender_force`, valid only alongside `rerender_now` and a positive expected PID. Keep transcript, identity, ownership and restart-lock guards on both client and owner paths.

## Risks / Trade-offs

- A forced repair loses scroll position → this is the deliberate action's intended tradeoff; automatic repairs continue to hold.
- A confirmed second press can interrupt a reply or discard an ephemeral question/draft → the first press queues safely and explains how to force; confirmation is scoped to one pane and process and expires after three seconds.
