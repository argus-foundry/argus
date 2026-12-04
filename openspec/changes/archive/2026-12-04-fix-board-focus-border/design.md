## Context

The Tasks and Hera boards share one renderer, and their callers already pass the active pane's focus state. The Plan widget uses the shared pane styles for its own border and title.

## Goals / Non-Goals

**Goals**

- Match the Plan widget's pane styles in both board contexts.
- Preserve the count pill and the selected-card animation.

## Decisions

Use the caller's focus flag to choose the shared style in the board renderer. Draw the title in bold with that same style, matching other panes.

## Risks / Trade-offs

Test both board entry points through focus changes and check the title count pill separately.
