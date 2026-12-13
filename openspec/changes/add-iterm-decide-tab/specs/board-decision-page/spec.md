## ADDED Requirements

### Requirement: Open Decide in an iTerm2 browser tab

When the local TUI runs on macOS inside iTerm2 and the iTerm2 Browser Plugin is installed (found in `/Applications` or `~/Applications`, or registered with macOS Launch Services under bundle identifier `com.googlecode.iterm2.iTermBrowserPlugin`), the shared native Decide opener SHALL first open the launch URL in an iTerm2 browser tab in the Argus window, without requiring a saved iTerm2 profile. With no board tab present it SHALL create the tab immediately after the Argus tab. With a board tab already present, whether opened earlier in this process (in any iTerm2 window) or tagged by an earlier Argus run in the Argus window, it SHALL create the new board tab at that tab's position when that tab is a separate tab in the Argus window, otherwise immediately after the Argus tab, and close the old one, leaving exactly one board tab. It SHALL bring the new board tab to the front. It SHALL replace or close only sessions that iTerm2 reports as browser sessions, so a terminal session that sets the board tag on itself is never closed, and it SHALL close every other tagged browser session in the Argus window so exactly one board tab remains. Concurrent launches SHALL be serialized so they cannot leave two board tabs. If iTerm2 or the plugin is absent, the iTerm2 API is unavailable or refuses access, the Argus session cannot be found, any step before the new tab is requested fails, or those steps exceed approximately 1.5 seconds (measured after any earlier launch finishes), the opener SHALL continue with the default-browser behavior using the original launch URL. It SHALL NOT request the new tab with less than approximately 0.5 seconds of that budget left. Once the new tab has been requested, creating it SHALL have its own short time limit of approximately 2 seconds, and only a failure to create it SHALL fall back. Failures tagging the new tab, closing old board tabs or bringing the new tab to the front SHALL be logged and SHALL NOT open the default browser, because the board tab already exists. The launch URL SHALL NOT be logged, persisted by Argus, or passed on a command line by either the iTerm2 path or the default-browser tab reuse. Fallback reasons SHALL be logged without credentials, at most once per process per reason.

#### Scenario: First launch inside iTerm2

- **WHEN** Argus runs inside iTerm2 with the Browser Plugin installed and no board tab exists, and the user launches Decide
- **THEN** a new iTerm2 browser tab opens immediately after the Argus tab showing the launched board, and that tab comes to the front

#### Scenario: Relaunch replaces the board tab

- **WHEN** a board tab opened by Argus exists in the Argus window and the user launches Decide again
- **THEN** a new board tab with the new launch takes that tab's position, the old board tab closes, and exactly one board tab remains

#### Scenario: Board tab from an earlier Argus run

- **WHEN** Argus restarts and a board tab tagged by the earlier run is still open in its window, and the user launches Decide
- **THEN** that tagged tab is replaced in place rather than a second board tab being added

#### Scenario: Terminal session tagged as the board

- **WHEN** a terminal (non-browser) session in the Argus window carries the board tag and the user launches Decide
- **THEN** that terminal session is left open and the board opens in a new browser tab

#### Scenario: Rapid repeated launches

- **WHEN** the user launches Decide twice in quick succession
- **THEN** exactly one board tab remains after both launches finish

#### Scenario: Cleanup step fails after the tab opens

- **WHEN** the new board tab is created but closing the old board tab or bringing the new tab to the front fails
- **THEN** the failure is logged, and the default browser is not opened

#### Scenario: iTerm2 path unavailable

- **WHEN** Argus is not running inside iTerm2, the Browser Plugin is not installed, the iTerm2 API is disabled or denies access, or the attempt takes longer than about 1.5 seconds
- **THEN** the default-browser opener receives the original launch URL and the reason is logged without the URL

## MODIFIED Requirements

### Requirement: Reuse the native Decide tab

Native Decide launchers SHALL use a shared opener. When the iTerm2 browser tab path applies and succeeds, the opener SHALL use it and SHALL NOT also open a default-browser tab. Otherwise, on macOS it SHALL attempt to activate an existing tab in the default browser whose origin and `/decide` path match the launch URL, regardless of the current board or query. It SHALL raise the matched window, select the tab, and hand off the requested board and item without replacing an active Decide document. The existing opener SHALL run on other platforms and whenever reuse is unavailable, denied, or exceeds approximately 1.5 seconds. Automation denial SHALL be logged at most once per process without credentials.

#### Scenario: Relaunch an open board

- **WHEN** a supported default browser has the Decide page open and the user launches the same board from Argus
- **THEN** the existing tab comes to the front, the page applies the new launch session and the existing item-focus rules, and typed notes remain in the page

#### Scenario: Switch boards from Argus

- **WHEN** a supported default browser has Decide open on another board for the same Argus instance
- **THEN** the same document selects the requested board and keeps its drafts across boards

#### Scenario: Reuse unavailable

- **WHEN** the platform or browser lacks reuse support, a matching tab is absent, or automation fails or times out
- **THEN** the standard opener receives the original launch URL

#### Scenario: iTerm2 tab takes precedence

- **WHEN** the iTerm2 browser tab path opens the launch successfully
- **THEN** no default-browser tab is activated or opened for that launch
