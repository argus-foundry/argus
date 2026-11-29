## MODIFIED Requirements

### Requirement: On-demand re-render hotkey

The `agent.rerender` action SHALL run the size-drift kick (stop and resume at the current pane width, retaining existing composer draft restoration) for the focused agent. It SHALL bypass debounce, automatic retry timers and the scrolled-up keep-place hold in both Tasks and Hera, including a remote TUI. A busy, prompt-blocked or draft-holding agent SHALL queue with a status-bar explanation and the existing "Re-render pending" status. Both Tasks and Hera SHALL retry a queued request on the next UI tick while its pane is visible, without the automatic dwell or backoff, until it succeeds or 10 minutes pass. With no drift it SHALL be a no-op with a status-bar notice. Each invocation SHALL be logged with its outcome. Process identity, resumable transcript, in-flight restart, resident ownership and graduation guards SHALL remain enforced.

#### Scenario: Hotkey re-renders

- **WHEN** the notice is showing, the agent is idle and the user presses the bound key
- **THEN** the session is stopped and resumed at the pane width and the notice clears

#### Scenario: Hotkey ignores the scroll hold

- **WHEN** an idle agent's pane is scrolled up and the user requests a forced rerender
- **THEN** repair begins without waiting for the bottom, the debounce dwell or an automatic retry timer

#### Scenario: Hotkey respects the prompt gate

- **WHEN** the agent is blocked on an AskUserQuestion prompt and the user presses the key
- **THEN** the agent is not stopped and the status bar says the re-render is pending

#### Scenario: Hotkey with no drift

- **WHEN** the width is inside the margin and the user presses the key
- **THEN** nothing restarts and the status bar says history already matches this width

#### Scenario: Queued Hera request retries when safe

- **WHEN** a Hera forced rerender queues while busy and the agent becomes idle
- **THEN** the next UI tick retries at that pane's current width without a 300ms dwell or 10s retry delay
