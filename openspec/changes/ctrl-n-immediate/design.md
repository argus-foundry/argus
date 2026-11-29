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
- Busy/prompt/draft overrides and same-width repair await the coordinator's user decision before implementation.

## Risks / Trade-offs

- A forced repair loses scroll position → this is the deliberate action's intended tradeoff; automatic repairs continue to hold.
