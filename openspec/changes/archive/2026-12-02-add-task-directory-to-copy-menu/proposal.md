# Add task directory to the TUI copy menu

## Why

The Tasks tab's copy menu can copy task metadata, but not the task's working directory. Users should be able to paste the task's worktree path without finding it elsewhere or entering the terminal.

## What changes

- Append **Directory** to the existing `c` menu when the selected task has a recorded worktree path. Copy that path as plain text using the existing clipboard flow.
- Keep the current keys and the position of Name, Prompt, and ID. If there is no recorded worktree, omit Directory rather than guessing from the project or local filesystem.

## Frontend parity and non-goals

- No REST changes; the task path is already exposed as `worktree_path`. A remote TUI copies the daemon-host path to the clipboard of the machine running the TUI.
- The desktop web workspace rail already offers **Copy worktree path**. The PWA remains unchanged; **PWA task-directory clipboard action** is a follow-up.
- macOS already displays the worktree path in Task Info. **macOS Task Info: Copy Worktree Path** is a follow-up; this change is limited to the existing TUI modal.
