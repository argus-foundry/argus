# Native macOS app (`macos/`) — gotchas

The `macos/` SwiftPM package (ArgusKit SDK + Argus SwiftUI app) is a thin REST/SSE client of the daemon. Landmines below are Swift/SwiftPM/toolchain quirks, NOT feature descriptions.

## `swift test` silently runs ZERO tests on a CLT-only install

**On a Command Line Tools install (no Xcode), `swift test` builds the `.xctest` bundle but `swiftpm-testing-helper` cannot execute it and exits 0 without running a single test — even a deliberately failing test "passes".** The suite is therefore an **executable target** (`ArgusKitTests`) that calls swift-testing's entry point directly; run it via `make mac-test` (`swift run ArgusKitTests`), never `swift test`. A deliberately-failing canary proved the silent no-op. `make test`/CI does not cover Swift — the only real Swift gate is `make mac-test`.

## SwiftPM's sandbox cannot NEST inside an argus agent sandbox

**Every `swift build`/`swift run` needs `--disable-sandbox`.** SwiftPM sandboxes manifest/plugin compiles via `sandbox-exec`, and macOS forbids a nested sandbox — inside an argus agent sandbox (how this repo is dogfooded) the build dies with `sandbox_apply: Operation not permitted`. The flag is baked into all `mac-*` make targets.

## swift-testing on CLT needs explicit framework/rpath/plugin flags on a non-test target

**Because the suite is an executable (not a `testTarget`), SwiftPM does not auto-wire swift-testing's search paths** — `Package.swift` (`swiftTestingFlags()`) adds `-F`/`-rpath` to `<devdir>/Library/Developer/Frameworks` (Testing.framework) + `<devdir>/Library/Developer/usr/lib` (lib_TestingInterop.dylib) and `-plugin-path` to `<devdir>/usr/lib/swift/host/plugins/testing` (the `@Test`/`@Suite` macros). It **probes** candidate dev dirs with `FileManager` (honoring `DEVELOPER_DIR`) rather than shelling `xcode-select -p`, because the manifest sandbox forbids spawning subprocesses. On an Xcode install these paths are absent, the flags are skipped, and default resolution is left untouched.

## In Argus always write `_Concurrency.Task { }`, never bare `Task { }`

**ArgusKit exports a `Task` model type (the argus task) that shadows Swift Concurrency's `Task`** — a bare `Task { }` in Argus resolves to the wrong symbol. Every concurrency spawn/sleep/cancel in the app is fully qualified (`_Concurrency.Task`, `_Concurrency.Task.sleep`, `_Concurrency.Task.isCancelled`).

## The stream state machines' `streamOpening()` contract keeps reconnects alive

**A scheduled reconnect attempt MUST call `streamOpening()` when it starts dialing, or a failed attempt is swallowed and retries stop forever.** `scheduleReconnect()` leaves the phase in `.reconnecting`; `streamClosed()` returns nil in `.reconnecting` (so the old stream's own close does not double-book a reconnect). `streamOpening()` flips `.reconnecting → .connecting` so that when *this* attempt's stream closes, `streamClosed()` re-enters the backoff path with the grown delay. Without it, a daemon outage longer than one retry window kills reconnection permanently. `TerminalStreamSession` and `EventsStreamSession` share this exact pattern; tests pin it — and the same growth ladder is unaffected by the connected signal below because a dial that FAILS before the response never fires it.

**Carry the terminal process ID alongside the output cursor on each attach.** A `stale_session` conflict clears the old terminal state and reloads the snapshot. A historical log without a process ID cannot seed a live cursor.

## An open-but-silent SSE stream must render live, not "connecting" forever

**Phase only reaches `.live` on a NEW frame, so an idle agent (no output for minutes) would spin on "connecting" indefinitely — the stream wrappers therefore emit a synthetic connected signal the instant the HTTP response validates (2xx), before any frame.** `ArgusClient.stream(onOpen:)` fires the callback right after status validation; `terminalStream` yields it as `TerminalEvent.connected` (flows through `TerminalStreamSession.handle` → `.connecting`/`.reconnecting` → `.live`, resets backoff, `.ended` stays ended, offset untouched, no actions), and `eventsStream` yields `EventStreamItem.connected` (AppState calls `EventsStreamSession.streamConnected()`, same transition). It is NOT decoded from an SSEvent and must not advance the cursor/offset.

## Events consumption uses subscribe-before-snapshot fencing, client-side

**Open the `/api/events/stream` first and BUFFER decoded events, THEN fetch the `/api/tasks` snapshot as the baseline and drain the buffer on top** (`AppState.consumeEvents` / `eventBuffering`). Stream-before-snapshot closes the gap where an event committed between a snapshot and a later subscribe would be lost — mirroring the daemon's own SSE ring fencing (`internal/api/events_stream.go`). A `resync` or `unknown` event type must trigger a re-snapshot (`EventsStreamSession.effect` → `.resnapshot`), never a crash; `task.created`/`task.forked` also re-snapshot because the event lacks the full task shape.

## TerminalControllers are cached per task ID and pruned only on disappearance

**Terminal controllers are cached by task ID (`AppState.terminalControllers`) so switching tasks in the sidebar preserves scrollback**, and are torn down ONLY when the task drops out of an `/api/tasks` snapshot (`pruneTerminalControllers(keeping:)`) or the client is rebuilt. Do not tear a controller down on mere view disappearance — that loses the terminal buffer on every sidebar switch.

## `bytes.lines` swallows empty lines — never parse SSE with it

**Swift's `AsyncLineSequence` (`URLSession.AsyncBytes.lines`) silently drops empty lines, and SSE dispatches events on the blank line — parsed through it, NO event ever dispatches**: frames coalesce into one giant `\n`-joined payload that fails base64 at stream end, the resume cursor stagnates, and overlapping replays paint spliced garbage (stray `m`/`s`/`f` SGR terminators) over the terminal. `ArgusClient.stream` iterates raw bytes through `ByteLineSplitter` (preserves empties, strips `\r`, flushes trailing line); tests pin the empty-line property. Empirically verified: `"a\n\nb\n\n\nc\n"` yields `[a] [b] [c]` through `.lines`.

## SwiftTerm's TerminalView never takes first responder under SwiftUI hosting

**`TerminalView.mouseDown` only drives selection/mouse-reporting — it never calls `makeFirstResponder`, so a SwiftUI-hosted terminal is READ-ONLY (keystrokes never reach `keyDown`)**; a plain AppKit window's responder wiring masks this, `NSViewRepresentable` does not. `FocusTakingTerminalView` (TerminalTab.swift) overrides `mouseDown` (focus-then-super) and `viewDidMoveToWindow` (async focus grab on mount) so typing works on open and after clicking away and back.

## Ctrl+Z (0x1A) is stripped from outbound terminal input — never forward it

**A literal Ctrl+Z byte reaching the agent orphans the session, so the macOS app strips `0x1A` from ALL keyboard input before `POST /input`.** Claude Code's CLI runs its own background-session supervisor; a Ctrl+Z byte makes it reparent the session out of argus's process tree permanently and invisibly (argus's stop path can never signal it again). The TUI already guards this by never forwarding Ctrl+Z to the PTY (it remaps the key to a pane-zoom/fullscreen toggle). The macOS app has no analogous zoom surface, so it **swallows** the byte rather than remapping — the intent (Ctrl+Z never reaches the session) is mirrored, not the mechanism. The filter is a pure `ArgusKit.TerminalInput.sanitize(_:)` helper (in ArgusKit so it's testable from the `ArgusKitTests` target, which can't import `Argus`), called at the single outbound chokepoint `TerminalCoordinator.send`; it strips only `0x1A` (other control bytes — Ctrl+C `0x03`, Ctrl+Y `0x19`, ESC `0x1B` — pass through untouched) and logs each drop.

## `open Foo.app` does not pass environment variables

**The `ARGUS_MAC_*` launch hooks only work when the bundle binary is executed directly** (`macos/dist/Argus.app/Contents/MacOS/Argus`) — `open(1)` launches via launchd and drops the caller's environment.

## Needs-input notifications need a burst gate ON TOP OF the per-task dedupe, not instead of it

**`NotificationManager.pendingNeedsInput` only stops the SAME task from restacking its own banner — it does nothing to limit how many DIFFERENT tasks can each fire their own banner within the same second** (e.g. catching up on an SSE reconnect backlog, or several tasks legitimately hitting needs-input together), which reads to the user as a notification flood. The fix is `ArgusKit.NotificationFloodGate` (`AppState.needsInputFloodGate`), a pure sliding-window burst detector consulted per arrival in `AppState.addNeedsInput` *after* the per-task dedupe already passed: `window = 5s`, `burstThreshold = 3` — long/small enough to span a reconnect backlog without lumping together two genuinely-unrelated events minutes apart, and to let 2-3 tasks finishing around the same moment each keep their own banner. Arrivals at or under the threshold post individually and immediately (no added latency for the sparse, common case — this is NOT a blanket "one notification every N seconds" throttle); once threshold is exceeded, every further arrival in that burst is folded into one summary notification (`NotificationManager.notifyNeedsInputSummary`, fixed identifier `needs-input-summary` so it updates in place rather than restacking) instead of posting its own. The window is self-terminating (arrivals stop for 5s ⇒ state resets), matching the reported "self-terminates each time, but recurs" behavior. `NotificationManager` now imports ArgusKit for this one pure type (ids/names/dates only, never the ArgusKit `Task` domain model), so the file's existing `_Concurrency.Task` qualification (see above) is what keeps that safe.

## add-mac-hera-rail-toggle: sidebar-mode Hera tree — pure decision logic ahead of SwiftUI, single poll loop

**Both the sidebar Hera-tree grouping (`ArgusKit/HeraTree+Builder.swift`, `HeraTreeBuilder.build(_:HeraRoster) -> HeraTree`) and the dual-pane detail-pane selection (`ArgusKit/HeraDetailPaneResolver.swift`, resolving `(roster, selectedRoleID) -> HeraDetailPanes`) are pure, dependency-free functions living in ArgusKit, not the `Argus` app target** — mirroring the existing `TaskGrouping.swift`/`FileTree+Builder.swift` precedent. This is how they're unit-tested (`HeraTreeBuilderTests.swift`, `HeraDetailPaneResolverTests.swift`) despite this codebase having no SwiftUI/AppState test harness: every actual decision (which orchestrators nest under which bridging role, which pane is a terminal vs a read-only roster vs empty) lives in a plain function, leaving only thin, untested rendering glue in the `Argus`-target views. Reach for the same split before writing new Hera-related decision logic directly into a `View`.

**`HeraDetailView` runs NO roster-polling loop of its own — it reads the shared `AppState.currentHeraRoster` cache that `HeraTreeSidebar` already polls on its own ~5s cadence.** The two are always mounted together (sidebar/detail slots of the same `NavigationSplitView` whenever `sidebarMode == .hera`), so a second independent poll would only double the `/api/hera` request rate with no freshness gain. If `HeraDetailView` is ever made to render standalone without its sidebar sibling, it needs its own poll wired first — don't assume the cache populates itself.

## "Hera-managed" has no field on `ArgusKit.Task` — derive it from `/api/hera` by task id

**There is no `hera_managed`/similar flag on the `GET /api/tasks` wire shape** — the TUI's own classification (`hideHeraManaged`/`isHeraSpawnedWorker` in `internal/tui/taskview/tasklist.go`) is "does this task hold a live hera role binding," which on the wire only exists via the separate `GET /api/hera` roster's per-role `task_id`/`live` fields (`HeraTab` already cross-references this way to resolve a role's bound task). `AppState.heraManagedTaskIDs` rebuilds this set from the roster alongside every `/api/tasks` snapshot (`refreshHeraManagedTaskIDs()`, called from `refreshOnce()`) rather than adding a second independent poll timer — it is therefore only as fresh as the last task snapshot, not live-pushed like `needsInputTaskIDs`.

## `ISO8601DateFormatter` cannot be cached in a `static let` under strict concurrency

**A `static let` holding an `ISO8601DateFormatter` (or any mutable, non-`Sendable` Foundation formatter class) fails `swift build` under this package's strict-concurrency checking** — `error: ... is not concurrency-safe because non-'Sendable' type 'ISO8601DateFormatter' may have shared mutable state [#MutableGlobalVariable]` — even though the formatter is never mutated after its `formatOptions` are set once at construction; the compiler can't see that. `ClaudeSession.parseModTime`/`formatModTime` (`Models+ClaudeSession.swift`, add-mac-keybinding-parity Stage 6b) build a fresh formatter per call instead of caching one, since this type only ever decodes/encodes a handful of sessions at a time.

## Only `ClaudeSession.modTime` decodes to a `Date`; every other ArgusKit timestamp stays a raw `String`

**Every other RFC3339 timestamp in ArgusKit (`Task.createdAt`, `Schedule.createdAt`, etc.) is deliberately left as a `String`** (see `Models+Schedule.swift`'s doc comment) — there is no house `Date`-decoding strategy or shared `JSONDecoder.dateDecodingStrategy` to match. `ClaudeSession.modTime` (the Claude session picker's sort/relative-time field) is the first exception, and it has to tolerate Go's `time.Time` JSON marshaling, which renders a variable-length (or entirely absent) fractional-second suffix — `ISO8601DateFormatter`'s `.withFractionalSeconds` option is calibrated to exactly millisecond precision, so rather than gamble on how many digits Go trimmed to, the fractional part is stripped before parsing (sub-second precision has no observable effect on this feature).

## Terminal-safe chords are intercepted pre-SwiftTerm via a local `NSEvent` monitor, not SwiftUI Commands

**`FocusTakingTerminalView` (`TerminalTab.swift`) installs a SECOND local `NSEvent` monitor, matching `.keyDown`, alongside its pre-existing `.leftMouseDown` focus-reclaim monitor** (add-mac-keybinding-parity Stage 5, design.md D2) — it swallows the fixed 10-chord allowlist (`ArgusKit.TerminalChords.intercepted`: Cmd+↑/↓/←/→, Shift+↑/↓/PageUp/PageDown/End, Cmd+Shift+C) by returning `nil` from the monitor closure, and returns every other event completely unmodified. This has to happen BEFORE SwiftTerm's own `keyDown` runs — once a keystroke reaches `TerminalCoordinator.send(source:data:)` it's already bytes headed for `POST /input`, so a SwiftUI `.keyboardShortcut`/`.commands` handler downstream would be too late even if it fired at all (menu-bar key equivalents are a separate path, see "Shortcuts are menu-bar commands"). `TerminalChords`/`KeyChord` (`ArgusKit`, pure) are the single source of truth for the 10 chords, pinned by `TerminalChordsTests`; `KeyChordDecoding` (also `ArgusKit`, pure) holds the more error-prone virtual-keycode table so it's covered by real tests, while the `NSEvent`→`KeyChord` conversion (modifier-flag mapping) stays untestable-but-tiny glue in the App target. Dispatch calls into `AppState`/`TerminalController` (both `@MainActor`) from the monitor's nonisolated closure via `MainActor.assumeIsolated { }`, mirroring `TerminalCoordinator.send`'s own established pattern — safe because AppKit always invokes local event monitors on the main thread. Scroll actions use SwiftTerm's `scrollUp`/`scrollDown`/`scroll(toPosition:)`, never its `pageUp()`/`pageDown()` convenience wrappers, which forward a raw escape sequence to the PTY (leaking bytes to `POST /input`) whenever the alt screen is active.

**A second, DELIBERATELY SEPARATE allowlist in the same monitor swallows Cmd+Shift+U (Open PR) as a terminal-focused fallback for a chrome-level shortcut** — per an earlier stage's review finding, spec.md requires Open PR to fire from both global scope and the terminal-focused Terminal tab, and D2's "SwiftTerm might swallow it first" risk could equally apply to any Cmd-chord, not just the 10 in the design.md allowlist. This fallback chord is intentionally NOT a member of `TerminalChords.intercepted` — that set is exactly the 10 fixed chords `ChromeShortcutCollisionTests` checks for disjointness against every real chrome-level `.keyboardShortcut` — so keep any future "also needs a terminal-focused fallback" chrome shortcut in that second table, never merged into the first.

## The mac client's "is this task Claude-backed" check is an exclude-list, not an include-list

**`AppState.isLikelyClaudeBacked` mirrors the daemon's own `agent.Family.SessionSwitcher` guard (`internal/agent/backends.go`: claude + custom), not an include-list on Claude** — an unset, `"claude"`, or any unrecognized/custom backend *name* is treated as Claude-eligible, and only the three known non-Claude backend names are excluded. This is a client-side pre-filter only (skips an obviously-doomed `/claude-sessions` round trip so the Terminal tab's toolbar button can hide itself), never the authority: a custom backend name that happens to run a non-Claude command still passes this check and only surfaces as the daemon's 400, handled via `ActionErrorBanner` in `AppState.openClaudeSessionPicker(for:)`.

## Every mac-* target and `scripts/mac-app.sh` pass `--build-system native`

**SwiftTerm's Metal shader fails to compile under SwiftPM's default build system unless the separately-downloaded Metal Toolchain is installed**, so `make mac-build`/`mac-test`/`mac-run` (via `MAC_SWIFT_FLAGS`) and `scripts/mac-app.sh` all pass `--build-system native`; a bare `swift build` in `macos/` fails on a CLT-only machine.

## Shortcuts are menu-bar commands generated from `AppState.actions`

**Every user-invokable command is an `AppAction` in `AppState.actions` (`AppActions.swift`), which `AppCommands` renders as the menu bar and the command palette and `ShortcutsHelpSheet` lists; never add a hidden-button shortcut.** SwiftTerm's `TerminalView` has no `performKeyEquivalent` override, so main-menu key equivalents fire even while the terminal is first responder; only the fixed `TerminalChords` allowlist plus Cmd+Shift+U is swallowed earlier by the local `NSEvent` monitor. A new shortcut must also be added to `ChromeShortcutCollisionTests.chromeChords` (a hardcoded list with a count canary), or a collision with the terminal allowlist goes unnoticed.

## The `ARGUS_MAC_SNAPSHOT` hook opens a window and mutates the live session

**`ARGUS_MAC_SNAPSHOT=<png>` launches the full app, renders the main window to the PNG after `ARGUS_MAC_SNAPSHOT_DELAY` seconds (default 5) and quits — it is not a headless render.** It opens a window on the display, connects to the live daemon, auto-selects a task (`ARGUS_MAC_SELECT_TASK`, else the newest in-progress one) so its terminal attaches and its PTY is resized to the pane's geometry, and `ARGUS_MAC_SPLIT=1` toggles split, which persists to `UserDefaults` (`argusmac.splitDetail`) and sticks for later launches. The companion hooks are `ARGUS_MAC_SELECT_TASK` (id or exact name), `ARGUS_MAC_INITIAL_TAB`, `ARGUS_MAC_PALETTE` (`jump` or `commands`), `ARGUS_MAC_SIDEBAR` (`teams`) and `ARGUS_MAC_SPLIT` (`1`); all but the snapshot pair apply once on the first task snapshot.

## A horizontal `ScrollView` is greedy vertically — diff hunks need `fixedSize(vertical)` and a non-lazy stack

**A `ScrollView(.horizontal)` expands to all offered height, so each diff file's hunk scroller needs `.fixedSize(horizontal: false, vertical: true)` or a short diff fills the pane with blank space** (`DiffTab.swift`); its content also takes the pane width as `minWidth` (measured with `onGeometryChange`) so line tints span the pane while long lines still scroll sideways.

## Pinning is `POST /api/tasks/{id}/pin`; `pinned` rides on `GET /api/tasks`

**`ArgusTask.pinned` decodes from the `/api/tasks` snapshot and `AppState.setPinned` calls `ArgusClient.pinTask` (`POST /api/tasks/{id}/pin`), which enforces pinned/archived exclusivity server-side.** The old raw-task GET/PUT `ArgusClient.setPinned(id:pinned:)` is unused; do not route pin through it, since `PUT /raw` writes the row verbatim with no exclusivity.

## Hera board answers are frozen and retried verbatim

**Once an answer is submitted `HeraBoardSession` freezes the whole payload (random action id, item revision, choice, note) and a retry resends exactly that payload; regenerating the id or re-reading the item mid-retry makes the daemon treat the repeat as a second answer.** A clean 4xx on the first attempt unlocks the draft, but anything uncertain (transport error, 5xx, 408, 429) or a 4xx on a retry keeps it locked because the earlier attempt may have landed; success requires the result to echo the same item and action id.

**A board poll must never replace an item the human has a draft on.** `HeraBoardSession.applySnapshot` parks the newer copy in `pendingUpdate` and keeps the drafted one, so a silent overwrite would answer against a stale revision or discard the note.

## Cleanup returns counts only, and the clean endpoint takes a scope, not task ids

**`POST /api/maintenance/cleanup-candidates/clean` accepts `safe` or `all` and reports counts, so the sheet only ever sends `safe` and infers per-task Removed/Kept by diffing the candidate list before and after.** Never send `all` from the app; tasks with no verdict are shown as not yet checked, never as unsafe, and a compute pass is polled until the daemon reports it finished.

## Settings admin: PUT replaces the record, and Settings-owned confirmations render in the Settings window

**`PUT /api/projects` and `PUT /api/backends` replace the stored record, so the editors resend every editable field (omitting `profile` so the daemon keeps it) and the project account is a separate write made after the save.** If the account write fails the editor stays open on the saved name (`ProjectAccountError`) and a retry must update, not re-create. Delete confirmations for these tabs carry `isSettingsAdmin` so `ContentView` suppresses its own dialog and the Settings window shows it; without the flag the dialog appears in the main window behind Settings.

**Every change to projects, backends or accounts must reload the cached lists the New Task sheet reads (`settingsAdminDidChange`)**, or the sheet offers a deleted project or misses a new account until relaunch.

## Client-request tests must live in `ClientRequestTests` (shared `MockURLProtocol`)

**`MockURLProtocol` is process-global static state and only that suite is `.serialized`**, so a new suite using it runs in parallel and corrupts every other client test; add new client tests as an `extension ClientRequestTests` (see `SandboxProposalTests.swift`).

- **Poll config through the fallback refresh even when the event stream is healthy.** A file repair has no SSE event. Retain the last warning on request failure and ignore in-flight results invalidated by reconnect.

## Keep place across a resize kick (keep-place-clients)

**`ArgusClient.resize` reports `scrolledUp`/`composerDirty` and decodes `deferred`; the controller retries the SAME size while the daemon holds the kick.** The typed fold is the pure `KeepPlace.composerTyped`, fed from `enqueueInput` (post-Ctrl+Z-sanitize, user keyboard/paste only). The retry stops on no deferral, `terminalView.window == nil` (detached view) or `teardown()`; a new size cancels a pending retry of the old one. `ResizeResult.deferred` decodes as empty from an older daemon. Unverified without the GUI: SwiftTerm's real `canScroll`/scroll-position behavior on the alt screen and the timers end to end.

- **Native terminal snapshots retry `409 stale_session` while their load is active.** The owner can still be in prelaunch when a scoped SSE attach first detects that the previous process has retired.

- **A PID-less recorded snapshot cannot accept live bytes.** The first process or output frame triggers a fresh snapshot before the native terminal feeds that stream. Workspace also retries an interactive attach when its full snapshot reports recorded output.

- **The Settings Backends editor must not save a backend that has `EnvVars`.** `PUT /api/backends/{name}` carries no env_vars and `db.SetBackend` replaces the whole row, so a save erases a TUI-set mapping; the editor reads `/api/config` (`BackendDraft.envMappedNames`) and locks those rows (and all rows if that read fails). Named follow-up: make the daemon PUT preserve env_vars, then drop the lock.

- **Keep authenticated Argus board routes for macOS.** Native Decide uses the REST projections and response endpoints backed by Takk. The Hera roster already reports `board_unavailable` when reads fail. Rendering that field is a macOS follow-up.
