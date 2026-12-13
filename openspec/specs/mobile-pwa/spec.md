# Mobile PWA

## Purpose

The mobile PWA is the installable, offline-aware web client that lets a user manage Argus agent sessions from a phone. It ships as a single-page app shell (HTML, vendored xterm.js, manifest, icons) served by the REST API and cached by a service worker, an on-screen virtual key bar for keys iOS soft keyboards omit, a full-screen offline view when the daemon is unreachable, and OS integration via web share target and push-notification deep links.
## Requirements
### Requirement: Installable web app manifest

The app SHALL provide a web app manifest declaring a standalone, installable PWA with an app name, theme/background colors, and icon set so the OS can add it to the home screen and launch it chromeless.

#### Scenario: Manifest declares standalone display

- **WHEN** the OS reads `/manifest.webmanifest`
- **THEN** `display` is `standalone`, `start_url` is `/`, and both `theme_color` and `background_color` are set

#### Scenario: Icon set covers required sizes and purposes

- **WHEN** the OS selects an app icon
- **THEN** 192x192 and 512x512 PNG icons are available, including a `maskable` 512x512 variant

### Requirement: Service worker caches the app shell

The service worker SHALL cache the app shell (root document, manifest, vendored xterm.js/CSS, fit addon, icons) cache-first, serving cached assets immediately and refreshing them from the network in the background, so the SPA boots without a live connection.

#### Scenario: Shell asset served from cache

- **WHEN** a GET request targets a cached same-origin shell asset
- **THEN** the cached response is returned immediately and a background fetch refreshes the cache entry when the network response is OK

#### Scenario: Uncached GET falls back to network

- **WHEN** a GET request for a same-origin, non-`/api/` asset is not in the cache
- **THEN** the service worker fetches it from the network and caches a basic, OK response

#### Scenario: Cross-origin requests are not intercepted

- **WHEN** a request targets a different origin
- **THEN** the service worker does not intercept it and the browser handles it normally

### Requirement: API requests bypass the cache

The service worker SHALL treat `/api/*` requests as network-only and never cache them, because they carry authentication and dynamic data.

#### Scenario: API path is not cached

- **WHEN** a request path starts with `/api/`
- **THEN** the service worker does not intercept or cache the request and lets the browser fetch it from the network

### Requirement: Cache versioning busts stale shells

The service worker SHALL key its cache by a version string (`SW_VERSION`) and, on activation, delete every cache whose key differs from the current version, so bumping the version after any shell asset change replaces the stale cached shell on every installed device.

#### Scenario: Old cache versions purged on activation

- **WHEN** the service worker activates with a new `SW_VERSION`
- **THEN** all caches keyed by a different version are deleted and the worker claims existing clients

#### Scenario: New worker takes control immediately

- **WHEN** the service worker installs
- **THEN** it precaches the shell asset list and skips waiting so the updated worker activates without requiring all tabs to close

### Requirement: Offline view on repeated connection failure

The SPA SHALL show a full-screen offline view when the daemon becomes unreachable, requiring two consecutive `/api` poll failures before flipping (so a single transient hiccup does not eject the user), while the browser `offline` event flips immediately.

#### Scenario: Two consecutive failures trigger offline view

- **WHEN** two consecutive `/api` connection attempts fail
- **THEN** the offline screen is shown and the terminal stream, detail view, and open modals are torn down

#### Scenario: Browser offline event flips immediately

- **WHEN** the browser fires an `offline` event and a token is present
- **THEN** the offline screen is shown without waiting for the failure threshold

#### Scenario: Successful connection hides the offline view

- **WHEN** a connection attempt succeeds
- **THEN** the failure counter resets, the offline screen is hidden, and the user is returned to the main app (or the auth screen when no token is present)

#### Scenario: Retry from offline view

- **WHEN** the user taps Retry on the offline view with a saved token
- **THEN** the SPA re-attempts the connection and, on success, hides the offline view

### Requirement: Reconnect on browser online event

When the browser regains connectivity, the SPA SHALL re-attempt the connection if offline, and otherwise refresh the task list and re-attach the terminal stream for an in-progress task.

#### Scenario: Online event while offline view shown

- **WHEN** the browser fires an `online` event and the offline view is shown
- **THEN** the SPA retries the connection

#### Scenario: Online event re-attaches in-progress terminal

- **WHEN** the browser fires an `online` event while the main app is visible, a token is present, and the open task is in progress with no active stream
- **THEN** the SPA refreshes and re-attaches the terminal so disk-log replay runs on reconnect

### Requirement: Virtual key bar for missing soft-keyboard keys

The SPA SHALL provide a toggleable on-screen key bar that sends raw escape sequences for keys iOS soft keyboards omit (Esc, Tab, Shift+Tab, Enter, arrows) to the PTY, with its visibility preference persisted and the bar mounted only while the compose bar is visible.

#### Scenario: Key bar sends raw byte sequences

- **WHEN** the user taps a virtual key (e.g. Esc, Tab, an arrow)
- **THEN** the corresponding raw escape sequence is sent to the PTY over the same input path as typed text

#### Scenario: Visibility preference persists

- **WHEN** the user toggles the key bar
- **THEN** the preference is saved to local storage and restored on the next load

#### Scenario: Bar only mounts with the compose bar

- **WHEN** the key bar is enabled but the compose bar is not visible
- **THEN** the key bar is not displayed

### Requirement: Web share target prefills a new task

The SPA SHALL register a web share target at `/share`; when content is shared to the app it SHALL capture the shared fields, switch to the create-task view, and prefill the prompt with the combined content. The service worker SHALL serve the cached app shell for `/share` so the SPA boots even offline.

#### Scenario: Shared content prefills the create prompt

- **WHEN** the app is opened via a share to `/share` carrying title/text/url params
- **THEN** the SPA switches to the create tab and prefills the prompt with the non-empty shared fields combined

#### Scenario: Share fields are length-capped

- **WHEN** a shared field exceeds the per-field maximum
- **THEN** the field is truncated before being stored

#### Scenario: Share URL is stripped after capture

- **WHEN** the share landing is captured
- **THEN** the URL is rewritten to `/` so a refresh does not re-fire the share and the token does not linger in history

#### Scenario: Share target served offline

- **WHEN** a GET request hits `/share`
- **THEN** the service worker responds with the cached app shell

### Requirement: Push notification click deep-links to a task

A push notification carrying a task id SHALL, on click, focus an existing app window and open the deep-linked task without a reload when one exists, and otherwise open a fresh window deep-linked to the task; the SPA SHALL open the task once tasks have loaded.

#### Scenario: Existing window opens task without reload

- **WHEN** a notification with a task id is clicked and a same-origin window already exists
- **THEN** the service worker focuses that window and posts a message instructing the SPA to open the task, without navigating or reloading

#### Scenario: No existing window opens deep link

- **WHEN** a notification with a task id is clicked and no app window exists
- **THEN** the service worker opens a new window at `/?task=<id>`

#### Scenario: SPA opens deep-linked task

- **WHEN** the SPA receives the open-task message or boots with a `?task=` parameter
- **THEN** it opens the matching task, refreshing and falling back to the archived filter to locate it, and silently no-ops if the task no longer exists

### Requirement: Push notification rendering

On a push event the service worker SHALL display a notification using the payload title and body (with safe defaults when the payload is missing or malformed), tagged by task id so notifications for the same task collapse.

#### Scenario: Push displays notification with defaults

- **WHEN** a push event arrives with no data or unparseable data
- **THEN** a notification is shown with a default title and body

#### Scenario: Push notification tagged by task

- **WHEN** a push event carries a task id
- **THEN** the notification is tagged by that task id so repeat notifications replace rather than stack

### Requirement: Web new-task model select

The web new-task form SHALL present the model field as a per-backend `<select>` rather than a free-text input. The select SHALL be populated from the backend roster the form already fetches, which SHALL include a per-backend `models` list. The options SHALL be, in order: a `default` option (labeled to surface the backend's configured default model when one exists), the backend's known models, and a `custom…` option that reveals a text input for a model not in the list. When the backend selector changes, the model select SHALL be repopulated for the newly selected backend and reset to `default`.

The value submitted with the create request SHALL be: empty when `default` is selected (so the backend/CLI default applies), the chosen model when a listed model is selected, or the trimmed typed value when `custom…` is selected — matching the value semantics of the prior free-text field.

#### Scenario: Model select populates from the selected backend

- **WHEN** the user opens the web new-task form and selects a backend
- **THEN** the model select offers that backend's `default`, its known models, and `custom…`

#### Scenario: Changing backend repopulates the model select

- **WHEN** the user changes the backend selector after choosing a model
- **THEN** the model select is repopulated for the new backend and reset to `default`

#### Scenario: Custom model via the web form

- **WHEN** the user selects `custom…` and types a model identifier
- **THEN** the create request carries that trimmed identifier as the model value

### Requirement: Hera tab participates in the connection lifecycle

While the Hera tab is foregrounded, the periodic poll SHALL refresh the roster instead of the task list, and the roster fetch SHALL drive the same connection-tracking the task-list refresh does — updating the connection dot and the consecutive-failure count that promotes the offline view — so a daemon that becomes unreachable while the user is on the Hera tab is still detected. On reconnect (the retry action and the browser `online` event) the roster SHALL be refreshed when the Hera tab is the active tab.

#### Scenario: Offline detection on the Hera tab
- **WHEN** the daemon becomes unreachable while the Hera tab is foregrounded and the roster fetch fails repeatedly past the failure threshold
- **THEN** the connection dot turns to its error state and the offline view is shown, exactly as it would be from the task-list poll

#### Scenario: Successful fetch clears failure state
- **WHEN** a roster fetch succeeds
- **THEN** the consecutive-failure count is reset and the offline view is hidden if it was showing

#### Scenario: Roster refreshes on reconnect
- **WHEN** the browser fires the `online` event (or the user taps retry) while the Hera tab is active
- **THEN** the roster is refreshed rather than left stale until the next poll tick

### Requirement: Live system-metrics panel in Settings

The Settings view SHALL include a System panel that displays live host-load
metrics: CPU utilization percent and the 1/5/15-minute load average, memory and
swap usage (used/total with percent bars), disk usage of the Argus data-directory
filesystem (used/total/free with percent and the path), the Argus process resident
memory, host uptime, and the active/idle agent-session counts. The panel SHALL
fetch `GET /api/system-metrics` and refresh on a short interval (~2 seconds) only
while the Settings tab is visible, and SHALL stop refreshing when the user navigates
away so no background polling continues for a hidden tab. A metric reported as
unavailable SHALL be rendered as a placeholder (e.g. an em dash) rather than a
misleading zero.

#### Scenario: Panel populates on Settings open
- **WHEN** the user opens the Settings tab
- **THEN** the System panel fetches metrics immediately and renders CPU, load, memory, swap, disk, process memory, uptime, and session counts

#### Scenario: Panel refreshes live while visible
- **WHEN** the Settings tab remains open
- **THEN** the panel re-fetches and re-renders the metrics roughly every 2 seconds

#### Scenario: Polling stops when the tab is hidden
- **WHEN** the user navigates away from the Settings tab
- **THEN** the refresh interval is cleared and no further metric fetches occur until the tab is reopened

#### Scenario: Unavailable metric shows a placeholder
- **WHEN** a metric is reported unavailable by the API
- **THEN** that row renders a placeholder instead of a numeric value

### Requirement: Open Link modal marks pull-request links

The web client's Open Link modal SHALL render a "PR" badge before any link row
whose URL is a pull request or merge request, and SHALL render no badge for any
other link. The PR judgement SHALL come from the `isPR` field on each link
returned by `GET /api/tasks/{id}/links` (server-classified by the shared `links`
package), so the client does not re-derive it. The badge SHALL be inserted using
the DOM API as a separate element, never via `innerHTML`, preserving the
existing invariant that agent-controlled label/URL text is only ever set through
`textContent`.

#### Scenario: PR link shows a badge

- **WHEN** the links payload contains a link with `isPR: true`
- **THEN** its row in the Open Link modal SHALL show a "PR" badge before the link text

#### Scenario: Non-PR link shows no badge

- **WHEN** the links payload contains a link with a falsy `isPR`
- **THEN** its row SHALL show no PR badge

### Requirement: Terminal Ctrl+Z guard prevents session orphaning

The SPA terminal SHALL intercept a bare `Ctrl+Z` at the xterm.js key-event layer (before any byte is emitted to the input path) so the `0x1a` (SIGTSTP) byte can never reach the agent's PTY through the keyboard. A bare `Ctrl+Z` is `Ctrl` held with neither `Meta` nor `Alt` and the `z` key (`Shift` is tolerated because `Ctrl+Shift+Z` yields the same byte). The guard SHALL swallow the key (no PTY byte, no default browser action) rather than remap it, and SHALL surface a brief explanatory notice. `Cmd+Z` (the browser/textarea undo, `metaKey`) SHALL NOT be intercepted.

Rationale: Claude Code's CLI backgrounds a session that receives `SIGTSTP` into its own supervisor, reparenting it out of argus's process tree permanently and invisibly — orphaning the worker. The TUI already guards this on every surface; this is the parity guard for the web/PWA terminal.

#### Scenario: Ctrl+Z is swallowed, not forwarded to the PTY

- **WHEN** the terminal has keyboard focus and the user presses `Ctrl+Z`
- **THEN** no `0x1a` byte is written to the task's input endpoint and the browser's default action for the key is suppressed

#### Scenario: Ctrl+Z surfaces an explanatory notice

- **WHEN** the user presses `Ctrl+Z` with the terminal focused
- **THEN** a brief toast explains that the key is disabled because it would background the agent

#### Scenario: Normal keystrokes still forward

- **WHEN** the terminal has keyboard focus and the user types a printable key
- **THEN** the corresponding byte is forwarded to the task's input endpoint as before

#### Scenario: Cmd+Z is not intercepted

- **WHEN** the user presses `Cmd+Z` (metaKey) with the terminal focused
- **THEN** the guard does not intercept the key (browser/textarea undo behavior is unaffected)

### Requirement: Web new-task sandbox override select

The web new-task form SHALL present a Sandbox override `<select>` alongside
the existing Backend and Model fields, offering exactly three options:
`Inherit` (value `""`), `Enabled` (value `"enabled"`), and `Disabled` (value
`"disabled"`), defaulting to `Inherit`. The selected value SHALL be submitted
as `sandbox_override` in the create-task request body.

#### Scenario: Sandbox select present and defaults to Inherit

- **WHEN** the user opens the web new-task form
- **THEN** it shows a Sandbox select defaulted to `Inherit`

#### Scenario: Inherit submits no override

- **WHEN** the user submits the form without changing the Sandbox select
- **THEN** the create request carries an empty `sandbox_override`

#### Scenario: Enabled or Disabled submits that override

- **WHEN** the user selects `Enabled` or `Disabled` and submits
- **THEN** the create request carries `sandbox_override` set to `"enabled"` or `"disabled"` respectively

### Requirement: Task detail occupies the visible mobile viewport

The mobile PWA SHALL keep an open task detail panel aligned with the visible viewport and its controls accessible when the soft keyboard is closed or open. Viewport updates SHALL preserve terminal touch and momentum scrolling.

#### Scenario: Open after browsing a long task list

- **WHEN** the user opens a task after scrolling the task list
- **THEN** the detail header begins at the top of the visible viewport and the composer remains within it

#### Scenario: Keyboard is dismissed

- **WHEN** the user taps Send and the soft keyboard closes after the detail view was sized and translated for it
- **THEN** the detail panel expands to the visible viewport and does not leave the task list exposed above it

#### Scenario: App returns to foreground

- **WHEN** the mobile app returns to the foreground with a task detail open
- **THEN** the panel reconciles its viewport size and position even if the browser did not deliver a usable earlier viewport event

#### Scenario: Terminal momentum scroll is active

- **WHEN** the visual viewport changes during a terminal touch or momentum scroll
- **THEN** geometry writes wait until scrolling settles, without interrupting the gesture

### Requirement: Backend-conditional skill autocomplete trigger

The web New Task prompt and the agent-view compose bar SHALL offer skill
autocomplete when the whitespace-delimited token at the cursor begins with
the backend’s skill prefix from the backend listing: `$` for Codex, `/skill:`
for Pi, and `/` for other backends. For Pi, suggestions SHALL only be offered
at the start of the trimmed input, and a bare `/` SHALL also offer the list. Each input SHALL resolve its own trigger independently from its own
backend context (the New Task prompt from the selected `#create-backend`
option; the compose bar from the currently open task's backend) so the two
inputs can show different triggers at the same time. Accepting a suggestion
SHALL replace the triggering token with the insertion prefix plus the skill name and a
trailing space. Changing the New Task form's selected backend while its
dropdown is open SHALL close the dropdown rather than leave it keyed to the
old prefix.

#### Scenario: Codex task compose bar opens on `$`

- **WHEN** the user, composing a message to a Codex-backed task in the
  agent-view compose bar, types `$p`
- **THEN** the autocomplete dropdown opens with skills whose name contains
  `p`

#### Scenario: Claude task compose bar ignores `$`

- **WHEN** the user, composing a message to a Claude-backed task, types `$p`
- **THEN** the autocomplete dropdown does not open

#### Scenario: Claude task compose bar still opens on `/`

- **WHEN** the user, composing a message to a Claude-backed task, types `/re`
- **THEN** the autocomplete dropdown opens with skills whose name contains
  `re`

#### Scenario: New Task prompt follows the selected backend

- **WHEN** the user selects Codex in the New Task form's backend dropdown and
  types `$p` in the prompt
- **THEN** the autocomplete dropdown opens with skills whose name contains
  `p`

#### Scenario: Switching backend closes a stale dropdown

- **WHEN** the New Task form's autocomplete dropdown is open for one backend's
  trigger and the user changes the selected backend
- **THEN** the dropdown closes

#### Scenario: Pi skills in both web inputs

- **WHEN** the user types a leading `/` or `/skill:rev` in the New Task prompt or the compose bar targeting a Pi-family backend
- **THEN** the dropdown shows all skills or skills whose name contains `rev`, respectively
- **AND** accepting `review` inserts `/skill:review ` without submitting
- **AND** a Pi skill token after ordinary prompt text does not open the picker

### Requirement: Swipe gestures on task rows change task status

The web task list SHALL let a touch user swipe a task row horizontally to change its status. Swiping a row left SHALL mark the task `complete`. Swiping a `complete` row right SHALL mark it `in_review` (active again). While dragging, the row SHALL translate with the finger and reveal a labelled, coloured action behind it; releasing beyond a commit threshold SHALL apply the status change via `POST /api/tasks/{id}/status`, and releasing short of it SHALL snap the row back with no request. Predominantly vertical gestures SHALL be left to list scrolling. A swipe in a direction that does not apply to the row's status SHALL NOT send a request. A completed swipe SHALL NOT also open the task detail.

#### Scenario: Swipe left completes a task

- **WHEN** the user swipes a non-complete task row left past the commit threshold
- **THEN** the client posts `{"status":"complete"}` to `/api/tasks/{id}/status` and the list re-renders with the task shown as complete

#### Scenario: Swipe right reactivates a complete task

- **WHEN** the user swipes a `complete` task row right past the commit threshold
- **THEN** the client posts `{"status":"in_review"}` to `/api/tasks/{id}/status` and the list re-renders with the task no longer complete

#### Scenario: Short swipe snaps back

- **WHEN** the user releases a horizontal drag before the commit threshold
- **THEN** the row animates back to rest and no request is sent

#### Scenario: Vertical scroll is not hijacked

- **WHEN** a touch gesture on a row moves mostly vertically
- **THEN** the list scrolls normally and the row does not translate

#### Scenario: Inapplicable direction does nothing

- **WHEN** the user swipes a `complete` row left, or a non-complete row right
- **THEN** no status request is sent and the row snaps back

#### Scenario: Request failure restores the row

- **WHEN** the status request fails
- **THEN** the row snaps back to its prior state and an error toast is shown

#### Scenario: Swipe does not trigger a tap

- **WHEN** a swipe gesture ends over the row
- **THEN** the task detail view is not opened

#### Scenario: Completing a running task stops its session

- **WHEN** the user swipes a task whose status is `in_progress` to complete
- **THEN** the client first posts `/api/tasks/{id}/stop` and then the `complete` status, so no agent keeps running under a completed task

### Requirement: Decision page bypasses the service worker cache

The service worker SHALL treat `/decide` as network-only, never serving it from or writing it to the shell cache, so a stale page or a ticketed URL is never cached. `/decide` SHALL NOT be listed in the cached shell assets. Because the worker script changes, `SW_VERSION` SHALL be bumped in the same change.

#### Scenario: Navigation to the decision page

- **WHEN** the browser navigates to `/decide` with the service worker active
- **THEN** the request goes to the network and no cache entry is created for it

#### Scenario: Version bump

- **WHEN** this change ships
- **THEN** `SW_VERSION` is `argus-shell-v95` so installed PWAs pick up the new worker

### Requirement: Direct Decide entry in the web app

The web app SHALL provide an always-available global Decide entry alongside its main navigation with a badge showing the total open decision and FYI count across eligible coordinators. It SHALL fetch counts with its existing master/device token in the authorization header on app entry, foreground return and existing visible polling cadence. Resolved items SHALL not count; read FYIs SHALL count. A failed count fetch SHALL show unavailable/stale state rather than a false zero. At zero the entry SHALL still open an empty page. The entry SHALL be usable and labeled at phone width without navigation overflow.

Activating Decide SHALL request an aggregate launch ticket using the existing credential in an API header, then navigate in the current browsing context to same-origin `/decide#t=<ticket>`. The device/master token SHALL never enter a URL, fragment, history entry or decision-page session storage. Launch failure or offline state SHALL remain in the app with retry feedback and SHALL not open an unauthenticated empty page. This flow SHALL require no TUI interaction or prior coordinator selection. Expiry and successful-close fallback SHALL provide a same-origin Return to Argus path.

#### Scenario: Phone-only launch

- **WHEN** Aaron taps Decide in the authenticated installed PWA with open items on two coordinators
- **THEN** the shared rail/drawer page opens with the first non-empty coordinator in rail order selected, without pressing `o` or choosing a coordinator first

#### Scenario: FYI-only count

- **WHEN** only three read, open FYIs exist
- **THEN** the entry badge shows 3 and launches the first non-empty board with FYIs selected

#### Scenario: Empty queue and failed counts

- **WHEN** the queue is empty
- **THEN** the entry remains available with a zero count; a failed later count request marks the count unavailable/stale rather than asserting zero

#### Scenario: No token in navigation

- **WHEN** a phone launch succeeds
- **THEN** the launch request carries the device credential only in its header and the navigation carries only a single-use fragment ticket stripped before exchange

#### Scenario: Offline launch

- **WHEN** the launch request cannot reach the daemon
- **THEN** the PWA remains visible with retry feedback and no page session is fabricated

### Requirement: Decide shell updates preserve cache and credential boundaries

The service worker SHALL continue treating `/decide` as network-only and outside `SHELL_ASSETS`, and SHALL NOT cache decision data, count/session responses or mutation responses. Changes to any shell asset under `internal/api/static/` SHALL include a `SW_VERSION` bump in the same implementation change so installed PWAs receive the updated navigation and page. Polling SHALL remain the update mechanism; no live push dependency SHALL be added.

#### Scenario: Installed PWA updates

- **WHEN** the implementation changes the PWA entry or decide page
- **THEN** SW_VERSION advances from its then-current value and `/decide` and credential-bearing API responses remain outside the cache

### Requirement: Projects tab coordinator tree

The PWA SHALL provide the "Projects" tab (second tab, `g` hotkey) rendering `GET /api/hera` as a tree of coordinators arranged like the TUI rail: a Pinned section (pinned orchestrators, then pinned agents with their lineage), the Active, Backlog, Blocked and Done groups of top-level coordinators with exactly one group open at a time, a Freelance section, and a collapsed Archive section. Agents SHALL appear only under an expanded coordinator; nested sub-coordinators SHALL nest under their bridging row; hidden agents SHALL sit in a per-coordinator Archive fold. A collapsed coordinator SHALL still show the chain down to each agent waiting on the user. The tab SHALL offer a name filter that keeps ancestors, a jump-to-next-waiting control, and the existing orchestrator and role actions. All names rendered into the DOM MUST be HTML-escaped.

#### Scenario: Only coordinators at rest
- **WHEN** nothing is waiting on the user and no coordinator is expanded
- **THEN** only coordinator rows are listed under the open group

#### Scenario: Collapsed coordinator reveals a blocked agent
- **WHEN** an agent inside a collapsed coordinator is waiting on the user
- **THEN** that agent's row is shown beneath the coordinator and its other agents are not

#### Scenario: Opening a group closes the others
- **WHEN** the user opens the Backlog group
- **THEN** the Active group's rows are hidden

#### Scenario: Empty roster
- **WHEN** the roster has no orchestrators and no freelance roles
- **THEN** an empty state pointing at "+ Project" is shown

### Requirement: Projects tab glyphs and colours match the TUI

Row glyphs SHALL follow the TUI's status precedence (needs input, working, accepted, ready to close, failed, done, idle, live, not running), and their colours SHALL be the TUI theme's values, defined once as CSS custom properties: needs-input orange (never red), working spinner orange, idle moon blue, done green, failed red, selected row pink, archived and detached rows dim, "PR" tag blue, board envelope red, orange or blue by urgency.

#### Scenario: Needs input is orange
- **WHEN** a role is waiting on the user
- **THEN** its `?` glyph uses the needs-input orange token

### Requirement: Projects tab narrow layout

On narrow screens, tapping a coordinator or sub-coordinator row SHALL request that role's board decision link and navigate to the returned same-origin Decide page; the disclosure control SHALL expand its agents, "Join" SHALL open its session, and tapping an agent or freelance row SHALL open that session. Open group, expanded rows, scroll position and the return to this tab SHALL be restored after coming back, using browser storage that fails safely.

#### Scenario: Open a board
- **WHEN** the user taps a coordinator row on a phone
- **THEN** the browser navigates to Decide with that coordinator's board selected

#### Scenario: Board unavailable
- **WHEN** the link request fails
- **THEN** a message is shown and the tab stays in place

#### Scenario: Return restores the tree
- **WHEN** the user returns to the app after opening a board
- **THEN** the Projects tab is shown with the same open group, folds and scroll position

### Requirement: Projects tab wide layout

On wide screens (at least 660 by 500 CSS pixels) the tab SHALL show the tree as a left rail of about 28% width and the selected coordinator's board on the right under a header with its name and "Join session". The board SHALL be framed only when the Decide response headers permit same-origin framing. Otherwise, the pane SHALL show an "Open board" link-out. A session opened from the board header's "Join session" button SHALL cover the full app viewport. Session joins from the Projects rail SHALL cover only the right pane.

#### Scenario: Framing allowed

- **WHEN** `/decide` permits same-origin framing
- **THEN** the pane shows the coordinator's board in a frame, and joining a session and returning does not reload it

#### Scenario: Framing refused

- **WHEN** `/decide` responds with `frame-ancestors 'none'`
- **THEN** the pane shows the "Open board" control and no frame

#### Scenario: Session over the board

- **WHEN** the user activates "Join session" in the board header
- **THEN** the terminal covers the full app viewport, including the Projects rail and board pane
- **AND** "‹ Board" reveals the same selected board

#### Scenario: Session from the rail

- **WHEN** the user opens a session from the Projects rail, including after returning from a fullscreen session
- **THEN** the terminal covers the board pane and the rail stays usable

### Requirement: Start a project from the web

The Projects tab SHALL offer "+ Project", a form with Repository, goal and optional name, and under Advanced: agent backend (Claude-capable only), account, model and base branch. Submitting SHALL call `POST /api/hera/orchestrators`, then show and join the new coordinator. A failure SHALL be shown in the form without losing its contents.

#### Scenario: Create and join
- **WHEN** the user submits a repository and a goal
- **THEN** the new coordinator appears selected and its session opens

#### Scenario: Goal required
- **WHEN** the goal is empty
- **THEN** the form says so and nothing is posted

### Requirement: Restore the last web view

The web SPA SHALL remember the last active tab and its displayed task, selected Projects role or Projects coordinator board, when present, in device-local browser storage. On ordinary startup and when Takk Decide opens the existing same-origin Argus return URL, the SPA SHALL restore that view after authentication and data load. Explicit task and share landings SHALL retain precedence.

#### Scenario: Restore the most recently displayed tab

- **WHEN** the user reopens Argus after visiting Tasks, Projects, New or Settings
- **THEN** the web SPA opens that tab

#### Scenario: Restore a selected session or coordinator board

- **WHEN** the last view showed a task detail, a Projects worker or coordinator session, or a coordinator board on a wide screen
- **THEN** the SPA reopens the same eligible selection using the current task and roster data

#### Scenario: Selection is unavailable

- **WHEN** the saved task is closed, archived or missing, or the saved Projects selection no longer has a live eligible target
- **THEN** the SPA opens the saved tab alone

#### Scenario: Closed detail stays closed

- **WHEN** the user closes the task or Projects session view before leaving the SPA
- **THEN** the next open restores the tab with the detail closed

#### Scenario: Return from Takk

- **WHEN** the user selects Back to Argus from Takk Decide opened via Argus
- **THEN** the SPA restores the Argus view previously displayed on that device

#### Scenario: Browser storage is unavailable

- **WHEN** browser storage for the last view cannot be read or written or the stored view is invalid
- **THEN** the SPA opens and remains navigable with its normal defaults

### Requirement: Side-by-side viewport segments split navigation and content

The web SPA and installed PWA SHALL span the full viewport for Tasks and Projects when the browser reports two side-by-side segments. The CSS media query SHALL activate the split independently of JavaScript posture notifications. The split SHALL also activate when valid side-by-side rectangles are exposed through the Viewport Segments API alone. Navigation and its controls SHALL fit the left segment, and the active content pane SHALL fit the right segment. Pane edges SHALL follow the reported segment bounds, and the hinge gap SHALL remain clear of pane content. The Tasks rail SHALL remain independently scrollable with task detail open. Projects SHALL offer in-pane board navigation in this posture, including below the ordinary wide-layout breakpoint. Posture-only changes SHALL preserve active content and terminal attachment. When entering or leaving the side-by-side split in an open view, the CSS layout change SHALL ease visible panes toward their new positions and widths in about a quarter second independently of JavaScript posture notifications. Terminal sizing SHALL reconcile when the CSS split marker changes and after pane motion settles. Initial layout and reduced-motion preferences SHALL suppress this animation. The existing responsive layout and navigation SHALL apply whenever two side-by-side segments are unavailable.

#### Scenario: Open task detail across a hinge

- **WHEN** the user opens a task in a viewport with two side-by-side segments of unequal widths and a hinge gap
- **THEN** the task rail remains visible and independently scrollable in the left segment and task detail fills the right segment without overlapping the hinge

#### Scenario: Use Projects across a hinge

- **WHEN** the user selects a coordinator and opens a session in Projects while the browser reports two side-by-side segments
- **THEN** the Projects rail stays usable in the left segment, and the board and then the session use the right segment

#### Scenario: Change posture with a task open

- **WHEN** side-by-side segments appear or disappear while the user views an active terminal
- **THEN** the open task stays selected, the terminal refits to the applicable layout, and the active attachment is retained

#### Scenario: Use a continuous or vertically segmented viewport

- **WHEN** the browser exposes a single viewport, exposes only stacked segments or lacks the Viewport Segments API
- **THEN** Tasks and Projects use their existing responsive layouts and navigation

#### Scenario: Use equal-width book segments reported through JavaScript

- **WHEN** a browser reports two equal-width side-by-side rectangles that meet at the fold and the CSS segment media query does not match
- **THEN** the shell spans both segments, navigation fills the left segment, and the active Tasks terminal or Projects board fills the right segment

#### Scenario: Fold without a JavaScript notification

- **WHEN** the CSS media query starts or stops matching and JavaScript receives no posture or media-query change notification
- **THEN** the active Tasks or Projects shell switches to the corresponding layout and Projects follows that layout for navigation

#### Scenario: Animate a live fold or unfold

- **WHEN** the split activates or deactivates in an already open Tasks or Projects view with ordinary motion preferences
- **THEN** the visible rail and content ease into the new layout, the active terminal retains its attachment, and the terminal refits after settling

#### Scenario: Open in book posture or use reduced motion

- **WHEN** the app first opens in book posture or the user changes posture with reduced motion enabled
- **THEN** the app applies and fits the layout immediately

### Requirement: Opt-in viewport diagnostics

The web SPA and installed PWA SHALL provide an opt-in viewport diagnostic via `?segments-debug=1`. The diagnostic SHALL show the window dimensions, CSS media query results, JavaScript segment rectangles, computed CSS segment values, and active layout path. It SHALL update on viewport and posture changes and show a timestamped history of the latest ten resize, orientation, media-query, segment geometry, pane transition, and CSS marker events. The opt-in SHALL persist locally and `?segments-debug=0` SHALL turn it off.

#### Scenario: Read diagnostics across a fold

- **WHEN** the user opts in and changes posture with Argus open
- **THEN** the overlay reflects the new reported geometry and active layout path without reloading the page

#### Scenario: Return without the query flag

- **WHEN** the user reloads with no flag after enabling diagnostics
- **THEN** the local opt-in still shows the overlay until the user disables it

#### Scenario: Diagnose a fold without a JavaScript media-query event

- **WHEN** the native CSS query changes without a JavaScript media-query change notification
- **THEN** pane motion still runs and the opt-in history shows the CSS marker and any pane transition events that were delivered

