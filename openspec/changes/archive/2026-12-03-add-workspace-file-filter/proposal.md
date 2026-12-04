# Add slash filtering to the terminal Workspace pane

## Why

The task list lets users press `/` and narrow it by typing. Finding a changed file in the task view's right-hand Workspace pane should work the same way.

## What changes

- Add a rebindable Workspace-only `/` action. Typing or pasting filters changed files by name or relative path as you type.
- Include changed files inside collapsed directories. Show matching files as a flat list of relative paths so identical basenames are distinguishable.
- Enter keeps the filter and resumes file navigation; Esc clears it and restores the normal tree. Clear the filter when switching tasks.
- Keep registered artifacts separate and available; they are not filtered as worktree paths.

## Scope and follow-ups

This is a TUI interaction for the existing Workspace changed-file inventory, not a repository-wide file search. No REST contract changes. The web Workspace Changes file filter and macOS Files-tab filter are named follow-ups; this change does not alter those clients.
