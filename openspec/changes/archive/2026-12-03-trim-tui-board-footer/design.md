## Context

The shared board renderer truncates a preformatted footer to the interior width. The task board fallback includes a palette context label.

## Goals / non-goals

- Display whole hints in both focused and unfocused board footers.
- Restore the task board's palette context label through a local Appearance toggle when there is room.
- Preserve the app-wide command palette and the direct board shortcut to Decide.

## Decisions

Compose the footer from ordered, complete hints. Measure each addition in terminal cells, counting the separator, and stop at the first hint that does not fit.

Append the optional label after the regular hints so enabling it never displaces a control. Use the local UI config and refresh the board immediately after a successful write.

## Risks / trade-offs

Some controls fall off the footer as the pane narrows. Help continues to list their bindings.
