## Context

Tasks already has three board display modes. The same display preference also lets the Hera board remain visible in focus mode.

## Goals / Non-goals

Give Tasks an independent enable switch that applies without a restart.

Web and macOS parity follow-up: expose the preference if either client adds an embedded Tasks board panel. The shared config snapshot includes the TUI preference. The existing web and macOS board experiences do not use it.

## Decisions

Store the switch as `ui.task_board` with a default of true. Use the existing Settings persistence pattern and update the cached Tasks board layout state after saving. Check the switch before applying per-task display overrides, so turning the board back on restores the previous layout policy.

Aaron chose `o` in decision #1251. Resolve `hera_board.decide` in the focused Tasks board and call the same launch method as its palette command. Use the live binding in the footer and keymap help.

## Risks / trade-offs

Turning the board off can hide the focused pane. Reuse the layout's existing terminal-focus fallback.

Scope board key handling to board focus so agent input and modal text fields receive their normal keystrokes.
