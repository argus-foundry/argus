## MODIFIED Requirements

### Requirement: On-demand re-render hotkey

The `agent.rerender` action SHALL stop and resume the focused agent at the current pane width, including when the width already matches. It SHALL bypass debounce, automatic retry timers and the scrolled-up keep-place hold in both Tasks and Hera, including a remote TUI. A first press on a busy, prompt-blocked or draft-holding agent SHALL queue with an explanation, the existing "Re-render pending" status, and a hint naming the live rerender binding to press again to force. A second explicit invocation on the same pane and process within three seconds SHALL bypass busy, prompt and unsent-draft checks. A different pane/process or an expired window SHALL begin a fresh safe request. Automatic queue retries SHALL never arm or consume the double-press window. Both Tasks and Hera SHALL retry a queued safe request on the next UI tick while its pane is visible, without the automatic dwell or backoff, until it succeeds or 10 minutes pass. Each invocation and safety override SHALL be logged. Process identity, resumable session/transcript, in-flight restart, resident ownership, graduation and operation-lock guards SHALL remain enforced on both presses. Automatic rerenders SHALL retain all existing gates and width-margin behavior.

#### Scenario: Hotkey re-renders

- **WHEN** the notice is showing, the agent is idle and the user presses the bound key
- **THEN** the session is stopped and resumed at the pane width and the notice clears

#### Scenario: Hotkey ignores the scroll hold

- **WHEN** an idle agent's pane is scrolled up and the user requests a forced rerender
- **THEN** repair begins without waiting for the bottom, the debounce dwell or an automatic retry timer

#### Scenario: Hotkey respects the prompt gate

- **WHEN** the agent is blocked on an AskUserQuestion prompt and the user presses the key once
- **THEN** the agent is not stopped and a queued notice explains how to force

#### Scenario: Hotkey with no drift

- **WHEN** the width is inside the margin and the user presses the key
- **THEN** the agent stops and resumes at the pane's current width

#### Scenario: Second press overrides work-loss gates

- **WHEN** a busy, prompt-blocked or draft-holding agent queues on the first press and the same pane receives a second press within three seconds
- **THEN** the agent stops and resumes without waiting for those gates to clear

#### Scenario: Confirmation window expires

- **WHEN** more than three seconds pass before a second press
- **THEN** the new press queues safely and begins a fresh confirmation window

#### Scenario: Queue retries cannot confirm a force

- **WHEN** the UI tick retries a queued busy request within the confirmation window
- **THEN** the agent remains running and only a second explicit invocation can bypass its safety checks

#### Scenario: Hard restart guards survive confirmation

- **WHEN** a second press would target a replaced process, a pending restart, a missing transcript or a task whose restart belongs to graduation/resident ownership
- **THEN** the existing hard guard prevents an unsafe restart

#### Scenario: Queued request stays with its process

- **WHEN** the process that queued a safe rerender is replaced before the retry
- **THEN** the queued request is dropped instead of restarting the replacement

#### Scenario: Remote force needs explicit identity

- **WHEN** a remote client sends `rerender_force` without `rerender_now` or a positive `expected_pid`
- **THEN** the request is rejected without restarting a session

#### Scenario: Automatic no-drift evaluation preserves explicit intent

- **WHEN** an explicit same-width request is queued and an automatic evaluation finds no width drift
- **THEN** the queued explicit request remains pending

#### Scenario: Queued Hera request retries when safe

- **WHEN** a Hera forced rerender queues while busy and the agent becomes idle
- **THEN** the next UI tick retries at that pane's current width without a 300ms dwell or 10s retry delay
