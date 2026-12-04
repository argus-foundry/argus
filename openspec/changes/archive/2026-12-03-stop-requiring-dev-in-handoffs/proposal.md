## Why

`argus-handoff` transfers context, but its "Invoke First" rule also chooses a workflow for the receiving agent. That can turn a generic skill such as `/dev` into an unintended prerequisite.

## What Changes

- Remove "Invoke First" from the handoff template and remove skill invocation instructions from the receiving prompt, in both delivery modes.
- Keep relevant user-supplied workflow context as reference when needed, without turning it into a new prerequisite. The receiving agent follows its own user and project instructions.

## Impact

Only the shared builtin skill text changes. Task creation, project routing, delivery modes, and specialized handoff templates are unchanged. No REST, TUI, web, or macOS changes are needed.
