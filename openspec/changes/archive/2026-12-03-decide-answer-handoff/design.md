## Context

Decide keeps the active item by record key. The live renderer retains unchanged card nodes and restores focus when a revised card is replaced.

## Goals / Non-Goals

- Match the approved Hand-off mockup for the web Decide page and preserve existing editing and navigation.
- Use the same progress controls on Decisions, FYIs, Actions and Todos, with a label appropriate to each tab.
- Independent TUI and macOS controls are outside this browser-only change.

## Decisions

- Persist the draft immediately. Measure the expanded and collapsed card and animate their height difference. Move focus to the next open card when the arrival starts.
- Defer live painting and relaunch while the answer transition owns the card DOM. Resume pending refreshes on completion using the existing refresh scheduler and focus restoration.
- Share one navigation path for J/K, arrows, dots and waiting cards. Reduced motion uses an opacity fade only.

## Risks / Trade-offs

- Concurrent pointer and keyboard input could answer a second card. Capture input until the transition releases the page.
- A refresh can arrive after lock-in starts. Re-fetch pending live snapshots when the transition finishes so the latest revision is applied.
