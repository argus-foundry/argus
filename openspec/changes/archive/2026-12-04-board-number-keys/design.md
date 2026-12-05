## Context

The coordinator and task boards share an option renderer. Both resolve board commands through the Hera Board keymap. The browser's Decide endpoint commits choices through `AnswerHeraBoardItems`.

## Goals / Non-goals

Match the option badges to configurable shortcuts within the focused local boards. Web and macOS shortcut design is outside the scope of this TUI change.

## Decisions

- Map each shortcut to an option position and submit the stored option ID and the selected item's displayed revision through the existing transaction off the UI thread.
- Show the contextual pick hint first so a narrow footer can fit the full shortcut label. Continue rendering only whole hints that fit.
- Count open attention across the source snapshot independently of the selected tab and read markers. Keep the unread rail signal tied to the existing predicate.
- Render history below open items using the existing bounded snapshot and compact resolved-row presentation. Keep Tasks history in its existing read-only section.
- Give Plan its own title when selected so a narrow empty Plan cannot be mistaken for an empty board.

## Risks / Trade-offs

A board can change between display and selection. The transaction checks the displayed revision and the TUI reports a conflict and refreshes when it detects one.
