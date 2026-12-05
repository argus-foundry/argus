## Context

Tab labels and badges compete for space in the phone strip. The current buttons can shrink below the width of their contents, and the strip allows horizontal scrolling.

## Goals / non-goals

Keep the full tab names, selected pill, accent colors, accessible counts, and input behavior. Scope the layout to the existing 600 CSS pixel phone breakpoint.

## Decisions

Use content-based button sizes, smaller horizontal padding and gaps, and hide zero badges with phone-only CSS. Step down the font if the narrowest test layout needs it. Use the existing Decide browser CI matrix to test both phone widths and verify desktop presentation.

Use the existing phone overflow sheet for the deferred toggle and share the current filter and deferred count with the desktop toolbar. Keep the overflow button beside Nothing queued while deferred items are available. When the queue is empty, the sheet shows the deferred toggle by itself.

## Risks / trade-offs

Single-digit counts can conceal space pressure. Verify all five tabs with two-digit fixture counts as well as zero and mixed counts.
