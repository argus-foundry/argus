## Context

The phone layout gives the board a bounded scrollport between the header and the footer.

## Goals / Non-Goals

- Make the primary response action easy to reach and keep the remaining actions in a phone-width sheet.
- Scope the change to the Decide web layout at 600 CSS pixels and below. The desktop and tablet footer keeps its layout. The TUI and macOS clients keep their existing Decide controls and REST contract.

## Decisions

- Move the real desktop secondary controls into a native modal dialog at the phone breakpoint so action handlers, labels, and validation stay shared.
- Keep the footer as a sibling of the scrollport in the viewport-height flex layout so the board automatically takes the remaining space.
- Hide the overflow trigger with an empty queue because the sheet actions all operate on queued responses.

## Risks / Trade-offs

- The phone sheet may outlive a queue change or viewport resize. Close it when the trigger becomes unavailable and move focus to an available control.
- Tap coverage uses the real scrollport and browser hit testing at 390px.
