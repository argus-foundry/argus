## Why

Starting a task from a shell currently means opening Argus or calling an API. A prompt entered from a project directory should be enough to launch a task without taking over the terminal.

## What Changes

- Add `argus start [-p <project>] '<prompt>'` (`--project` is the long form) as a local, non-interactive command.
- The CLI submits the prompt and current directory (or explicit project name) over the existing local daemon socket. The daemon resolves the project from its own configuration and task records, then starts a normal task through the shared headless creation path.
- Success reports the task ID and resolved project. Errors go to stderr with a nonzero exit status; this command never falls back to the TUI or an in-process runner.

## Scope

- `cli-task-launch`: local shell entry point and daemon-side project inference.
- No REST, MCP, or supervisor protocol change. TUI, web, and macOS keep their existing create flows and can all see the resulting ordinary task. Remote CLI launch and frontend equivalents of current-shell directory inference are separate follow-ups, not required for this local shell shortcut.
