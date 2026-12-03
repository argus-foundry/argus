## Context

The approved Aurora v0.2 prototype supplies the visual design and keyboard layout. The production page uses daemon snapshots, scoped sessions and receipt-safe drafts.

## Goals / Non-Goals

**Goals**

- Bring the approved Aurora presentation and interactions to the production page.
- Preserve the draft and submission contract across all supported item kinds.

**Non-Goals**

- Replicate the standalone web design in the TUI, web workspace board or macOS client.
- Change the REST contract or its existing event and submission logging.

## Decisions

- Derive folding and remaining counts from validated drafts. Keep server-supplied counts as the baseline for each kind.
- Track the active card and reopened response as transient view state.
- Keep the page self-contained and use a single stylesheet with a reduced-motion media query.

## Risks / Trade-offs

- A queued draft can still fail on submit. Keep attention and retry states expanded and preserve their existing recovery affordances.
