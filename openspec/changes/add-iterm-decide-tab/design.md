## Context

The board's Decide launch (`o` on a coordinator board, the Tasks board, and the command palette) mints a one-time ticket through the daemon and hands `http://127.0.0.1:7743/decide#ticket=…` to `decidelaunch.Open`, the single shared opener (`internal/tui/heraboard.go`). On macOS that opener first tries to reuse an existing Decide tab in Safari or a Chromium browser via AppleScript, then falls back to the system opener.

iTerm2 3.6 can host a WebKit browser session in a tab or split once the separate iTerm2 Browser Plugin is installed (iTerm2 finds it through Launch Services by bundle id, not only in `/Applications`). Hand tests on Aaron's machine (iTerm2 3.6.11) established:

- iTerm2 speaks API protocol 1.11. `Session.async_load_url` needs 1.12, so a script cannot navigate an existing browser session, and there is no JavaScript evaluation either.
- A new session created with profile customizations `"Custom Command": "Browser"` and `"Initial URL": <url>` opens as a browser at that URL, starting from the Default profile. No saved browser profile is needed.
- A user variable (`user.argusBoard`) set on that session reads back, so the session can be found again.
- Opening a replacement next to the tagged session and closing the old one replaces it in place.

## Goals / Non-Goals

**Goals:**

- Open Decide in an iTerm2 browser tab beside the Argus tab when the TUI runs in iTerm2 with the plugin installed.
- Keep exactly one board tab per Argus window, reused across launches and across Argus restarts.
- Never make a launch worse: the iTerm2 attempt is bounded to about 1.5 seconds, and any failure hands the original URL to today's opener, which keeps its own unchanged ~1.5s browser-tab reuse budget.
- No Python, no saved profile and no user configuration.

**Non-Goals:**

- A split pane beside Argus. Splitting narrows the Argus pane, which triggers the size-drift kill-and-resume rerender of visible agent panes. Aaron chose a tab.
- Keeping the page alive across launches. The page reloads on each launch; drafts survive through Decide's existing localStorage drafts. In-page handoff needs API 1.12 (`load_url`), a possible later improvement.
- A Settings or config switch. The feature is detected, not configured.
- SSH sessions, remote TUI (`--remote`), and terminals other than iTerm2.
- The web SPA and the macOS app: they are not terminal hosts. This is an intentional parity non-goal, not a follow-up.

## Decisions

### D1. Route inside `decidelaunch`, ahead of the browser-tab reuse

`decidelaunch.Open` gains a first step: if the iTerm2 path is eligible, try it under the same ~1.5s budget the AppleScript reuse already uses; on any error fall through to the unchanged existing flow with the original URL. The single call site in `heraboard.go` does not change, so every Decide launcher gets the behavior.

Eligibility: `runtime.GOOS == "darwin"`, a non-empty `ITERM_SESSION_ID` whose part after `:` is the session's unique identifier, and the Browser Plugin is installed. iTerm2 locates the plugin through Launch Services by bundle identifier `com.googlecode.iterm2.iTermBrowserPlugin`, not by folder. The live test found it working from `~/Downloads`. So Argus checks `/Applications/iTermBrowserPlugin.app` and `~/Applications/iTermBrowserPlugin.app` first (a stat, no subprocess), then asks Launch Services through a short `osascript` (`NSWorkspace URLForApplicationWithBundleIdentifier:`) bounded by the same budget. A positive answer is cached for the process; a negative one is re-checked on the next launch so installing the plugin needs no restart. All checks are injected through seams for tests.

*Alternative:* a separate opener chosen in `heraboard.go`. Rejected because it would split the "shared opener" requirement in two.

### D2. A tab, placed right after Argus's tab, replaced in place

Flow on each launch:

1. Connect and `ListSessions`. Find Argus's own window and tab by the session ID from `ITERM_SESSION_ID`. If not found, fail (fall back).
2. Find the board sessions: the session ID remembered in this process, if it still exists, plus every session in Argus's window whose `user.argusBoard` variable is `"1"` (tabs left by an earlier Argus run or a failed close). A candidate counts only if iTerm2 reports its profile property `Custom Command` as `"Browser"`. Any program in a terminal can set its own user variables with an escape sequence (OSC 1337 SetUserVar), so the tag alone must never authorize a force-close. A terminal session cannot become a browser session. The new tab goes at the position of the first board tab found.
3. `CreateTab` in Argus's window with custom profile properties `Custom Command = "Browser"` and `Initial URL = <launch URL>`. The tab index is the old board tab's index when replacing, otherwise Argus's tab index + 1.
4. Set `user.argusBoard = "1"` on the new session and remember its ID.
5. `Close` every old board session found in step 2 with `force`.
6. `Activate` the new session, selecting its tab and ordering the window front.

The whole flow runs under a package mutex, so two quick launches (each `o` press runs on its own goroutine) cannot both replace the same old tab. `CreateTab` is skipped (fall back) when less than ~500ms of budget remains, and once sent it gets its own short context, so a create that iTerm2 performs is not abandoned mid-flight and then duplicated in the default browser.

Creating the new tab before closing the old one means a failure partway leaves at worst two board tabs, never zero. A tag-set failure after creation is logged but not fatal, since the in-process memory still finds the tab.

*Alternative:* split pane. Rejected (see Non-Goals).

### D3. Go-native client in `internal/itermapi`, no new dependencies

- **Transport:** a websocket over the Unix socket `~/Library/Application Support/iTerm2/private/socket`, URL `ws://localhost/`, subprotocol `api.iterm2.com`, origin `ws://localhost/`. It uses the existing `github.com/coder/websocket` with an `http.Client` whose transport dials the Unix socket. Headers: `x-iterm2-cookie`, `x-iterm2-key`, `x-iterm2-advisory-name: Argus`, `x-iterm2-library-version: go argus`, `x-iterm2-disable-auth-ui: true`.
- **Auth:** iTerm2 consumes an AppleScript-issued cookie on use (the Python library re-requests one on every reconnect), so request a fresh cookie for every connection; never cache it. Run `/usr/bin/osascript` with `tell application "iTerm2" to request cookie and key for app named "Argus"`. The output is `"<cookie> <key>"`.
- **Wire format:** hand-written protobuf encoding using `encoding/binary` varints for exactly the fields needed. Field numbers come from iTerm2's `api.proto`:
  - `ClientOriginatedMessage`: `id=1`, `list_sessions_request=106`, `create_tab_request=108`, `activate_request=114`, `variable_request=115`, `close_request=131`. `ServerOriginatedMessage` mirrors these, plus `error=2`.
  - `CreateTabRequest`: `window_id=2`, `tab_index=3`, `custom_profile_properties=5` (repeated `ProfileProperty{key=1, json_value=2}`). `CreateTabResponse`: `status=1`, `session_id=4`.
  - `ListSessionsResponse.windows=1` → `Window{tabs=1, window_id=2}` → `Tab{root=3, tab_id=2}` → `SplitTreeNode{links=2}` → `SplitTreeLink{session=1, node=2}` → `SessionSummary{unique_identifier=1}`.
  - `VariableRequest{session_id=1, set=2 (Set{name=1, value=2}), get=3}`, `VariableResponse{status=1, values=2}`. Values are JSON-encoded.
  - `CloseRequest{sessions=2 (CloseSessions{session_ids=1}), force=4}`.
  - `GetProfilePropertyRequest{session=1, keys=2*}` (top-level field 110), `GetProfilePropertyResponse{status=1, properties=3* ProfileProperty}`.
  - `ActivateRequest{session_id=3, order_window_front=4, select_tab=5, select_session=6}` (matches the Python library's `async_activate`).
  - A non-OK `status` (non-zero enum) or a top-level `error` is an error.
- **Surface:** a narrow `Client` interface (`ListSessions`, `CreateTab`, `GetVariable`, `SetVariable`, `GetProfileProperty`, `CloseSessions`, `Activate`) so `decidelaunch` tests use a fake, and `itermapi` tests run against a fake websocket server on a short `t.TempDir()` socket path (macOS 104-byte socket-path limit).

*Alternatives:* a bundled Python helper (needs Python plus the `iterm2` module, and ~1s startup eats the budget); the `it2` CLI (cannot pass profile customizations, and is not installed by default); `google.golang.org/protobuf` with generated code (a large generated file and a new dependency for six messages; `protowire` alone would still add the module).

### D4. Secrets and logging

The launch URL carries a one-time ticket. It travels only inside the `Initial URL` profile property over iTerm2's private local socket. It is never logged, never written to disk by Argus, and never placed in a command line (the cookie osascript call carries only the app name). The pre-existing default-browser tab reuse also passed the ticket fragment as an osascript argument, visible in `ps`; it now passes the page and fragment through the child's environment, read with `system attribute`. Logs use the `[decide] iterm` prefix and record outcome, elapsed time and failure class (for example `not-iterm`, `no-plugin`, `auth-denied`, `no-own-session`, `timeout`, `rpc-error`), with the fallback reason logged once per process per class.

## Risks / Trade-offs

- **Unofficial protocol surface:** hand-encoded field numbers could drift in a future iTerm2. → Field numbers are pinned from `api.proto` and covered by golden-byte tests. Any decode or RPC error falls back to the browser, so drift degrades to today's behavior.
- **Permission prompts:** the first use shows iTerm2's API permission prompt and the per-site browser permission for `127.0.0.1`. A prompt can outlast the 1.5s budget, so that first launch falls back to the browser while the prompt stays up. → Accepted. Approving it makes later launches work. The fallback log line names `auth`/`timeout`.
- **Page reload on each launch:** in-memory page state (scroll, selection) is lost. → Drafts and queued responses persist in localStorage per the Decide spec. `load_url` support (API 1.12) can later navigate in place.
- **Two board tabs after a partial failure:** if closing the old tab fails. → Harmless and visible, and the next launch finds the remembered or tagged one and closes it.
- **tmux inside iTerm2:** `ITERM_SESSION_ID` is inherited, so the tab opens in the outer iTerm2 window. → Acceptable, and it still lands next to Argus's tab.
- **Plugin lookup cost:** when the plugin is not in an Applications folder, each launch spends one short `osascript` call (~100–200ms) asking Launch Services, until a positive answer is cached. → Bounded by the 1.5s budget, and the folder fast path covers the documented install location.

## Migration Plan

None. The feature is additive and detected at launch. Rollback is reverting the change; there is no stored state beyond an iTerm2 session variable.

## Open Questions

None. The hand tests resolved iTerm2's capabilities on the target machine.

## Alternatives considered

- **Split pane beside Argus:** the side-by-side view, but it resizes Argus and restarts visible agent panes. Rejected by Aaron.
- **Open the Argus web app in an iTerm2 tab:** no code, but it duplicates the TUI and needs a device-token login.
- **A new richer board page:** unnecessary. Decide already shows Decisions, FYIs, Actions, Todos and Tasks with a coordinator rail.

## Discovery findings

- Takk's embedded server on `:7746` serves no dashboard (`/` is 404). Decide via the Argus proxy is the full board UI.
- `decidelaunch.Open` has exactly one caller (`internal/tui/heraboard.go`).
- The Python `iterm2` 2.19 library exposes `async_load_url` gated on protocol 1.12 and has no JavaScript evaluation.
- iTerm2's browser profile type is stored as `"Custom Command": "Browser"`, with the page in `"Initial URL"`.

## Acceptance criteria

**Routing (D1):**

- **Running in iTerm2 with the plugin installed:** it should try the iTerm2 tab before any default-browser tab reuse.
- **iTerm2 path unavailable:** it should hand the original launch URL to the existing opener when not on macOS, not in iTerm2, the plugin is absent, the API is unavailable or denied, or the attempt exceeds about 1.5 seconds.

**Board tab (D2):**

- **No board tab yet:** it should open Decide in a new iTerm2 browser tab immediately after Argus's tab and bring it to the front.
- **Board tab already open:** it should replace that tab at the same position, leaving exactly one board tab.
- **Tab left by an earlier Argus run:** it should find and replace a tagged board tab in Argus's window.

**Secrets (D4):**

- **Link safety:** it should never log, persist or pass the launch URL on a command line.
