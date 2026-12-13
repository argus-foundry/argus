## Context

The physical Duo reacts to native CSS, while the timing of JavaScript viewport signals is still unconfirmed. The v150 animation was driven from JavaScript after layout synchronization.

## Decisions

- Use explicit pane widths, horizontal offsets and rail flex bases so CSS can interpolate across a media change.
- Limit motion to users who allow it and arm CSS transitions only after initial layout paints.
- Reconcile terminal fit from CSS marker changes and pane transition completion.
- Compare viewport rectangles on observed browser signals and record delivery time in a ten-entry diagnostic history.

## Risks and trade-offs

Playwright can suppress JavaScript notifications while the native media query changes. Physical playback during the operating system's own fold animation still needs device verification.
