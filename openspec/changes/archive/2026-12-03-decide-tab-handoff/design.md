## Context

The Decide web page already measures the outgoing card and hands focus to the next card after a decision is queued. Other tabs fold completed cards synchronously.

## Goals

Use the same timed transition for every direct completion, keeping existing queued-response and Undo semantics. The browser tests exercise touch input and the reduced-motion preference.

## Decisions

Use the existing closure predicate to distinguish completion from queued feedback and todo starts. Pass the actual response button and its text to the same animation used by decision choices. Preserve the re-render guard during the transition so live updates cannot replace measured nodes.

## Risks and trade-offs

The transition briefly blocks interaction. Existing consumers that act immediately after a completion must wait for the hand-off to finish.
