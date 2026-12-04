## Context

Decide already routes number keys through the active card and invokes the matching control.

## Goals / Non-Goals

Show the shortcut on each response button and let an unselected FYI accept a typed note as feedback.

## Decisions

Use the current button order as the numbering source. Invoke the same button handler for pointer and keyboard input. After Escape leaves a note, a supported number can reopen the active folded response and invoke its button. An implicitly queued FYI comment clears when its last feedback text or annotation is removed. An explicit response retains its existing validation.
