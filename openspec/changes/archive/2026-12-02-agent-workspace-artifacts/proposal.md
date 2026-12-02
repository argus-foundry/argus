# Workspace pane for files, diffs, and artifacts

## Why
The terminal agent view's right-hand Files pane is the natural place to discover what the current task produced, but registered artifacts are only discoverable through a separate browser.

## What changes
- Rename the right-hand pane to **Workspace**. Keep changed files and their diff actions.
- Add a virtual, visually distinct **✦ Artifacts** folder when the current task has manifest entries. List artifacts by title and open the selected entry through the existing artifact viewer.
- Fetch from the current task's artifact manifest independently of git (including for tasks without a worktree). Reuse the existing local and authenticated remote TUI stores.

## Non-goals
- No new REST endpoints, manifest fields, or publication behavior. The folder lists registered task artifacts, not Claude.ai links that were published without a manifest entry.
- **Combined Workspace browsing in Web and macOS** is a named follow-up, not part of this TUI layout change. The original Web app and desktop web workspace retain their existing artifact browsers; macOS presentation is unchanged.
