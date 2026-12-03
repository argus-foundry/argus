## Context

The approved terminal mockup describes an expanded task rail and a narrower focus rail. The coordinator page already shares the TUI board painter.

## Goals / non-goals

- Match the mockup’s board chrome and decision styling on both terminal entry points.
- Keep existing navigation, data visibility rules for open items, and Decide handoff. Decision submission and the new-item toast are outside this change.

## Decisions

- Draw the tinted ring during a normal board paint. Record visible selected-border cells so a timer frame can update just that perimeter on the tview event loop.
- Use the icon preference for caps. Use tcell’s terminal-palette mapping and explicit dark background colors where two nearby shades need to remain distinct.
- Keep the existing kind filters and All tab. Include a bounded read-only history below the open cards so resolved items stay visible without taking the cursor or increasing attention counts.

## Risks / trade-offs

- A modal can cover an otherwise visible board. The animation must target the front page only and stop on terminal focus loss.
- Narrow cards must wrap recommendations and longer option labels without covering the key chips.
