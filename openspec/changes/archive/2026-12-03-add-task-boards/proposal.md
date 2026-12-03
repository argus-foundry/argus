## Why

An Argus task outside a Hera team has no board for Aaron's decisions, FYIs, actions, and todos. Give it a board in the same Decide page so it can ask for input and receive answers without setting up a team.

## What changes

- Create a task-owned board on the first successful post from an eligible task with no Hera binding.
- List task boards by task name in a Tasks group below coordinator boards in `/decide`, and include their actionable items in Decide attention.
- Show the board in a wider split right rail below the Git and GitHub area in the expanded TUI task view. Add a display preference for focus mode, a board toggle, and a task-board attention count. Open the current task's board in Decide from either layout.
- Use the same terminal board component and split right-rail treatment for task and Hera coordinator boards.
- Deliver answers to the owning agent through the existing durable board inbox and doorbell.
- Tie the board to the task's lifecycle and keep it out of team views and team operations.
- Carry the existing board into the Hera coordinator view when its owner becomes a coordinator.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `coordinator-board` gains task ownership, lifecycle, and recovery rules.
- `board-decision-page` gains task navigation, labels, and attention.
- `hera-coordination` distinguishes a board binding from a team binding.
- `agent-view` gains the split task-board rail, display preferences, an attention indicator, and a Decide shortcut.

## Impact

- SQLite task and Hera storage, Hera MCP board and inbox tools, archive and recovery paths, and the Decide API and web page.
- The TUI adds a task panel. Web uses the shared Decide page for task boards. macOS has no new native task panel in this change.
