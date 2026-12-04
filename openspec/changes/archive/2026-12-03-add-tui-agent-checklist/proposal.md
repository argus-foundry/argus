## Why

The agent's plan scrolls out of the terminal while it works. A compact, opt-in checklist keeps progress and decisions in view.

## What Changes

- Add a live, persisted Settings toggle that defaults to Off.
- Render the active Claude Code or Codex plan in the task rail and show its current step in the status bar when the rail is closed.
- Allow the operator to expand and fold finished steps per task.

## Capabilities

### New Capabilities

- `tui-agent-checklist` displays a task's live agent plan and associated board blocker.

### Modified Capabilities

## Impact

The local TUI reads existing agent transcripts. Remote TUI, web and macOS checklist support are follow-ups that would require daemon-side checklist data.
