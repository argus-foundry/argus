## Why

The narrow TUI board footer cuts off its palette context label and can leave other hints partially visible.

## What changes

- Hide the task board's palette context label by default, with a persisted option to show it in Appearance settings.
- Keep only the leading hints that fit in full, in their existing order.

## Capabilities

### Modified capabilities

- `coordinator-board` — Fit whole hints in the shared TUI board footer.

## Impact

The shared renderer serves coordinator and task boards in the TUI. This change has no REST surface. The web and macOS clients have no counterpart to this TUI keyboard footer.
