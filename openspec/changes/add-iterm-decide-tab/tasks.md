**Design doc:** `openspec/changes/add-iterm-decide-tab/design.md`

## 1. Tests

- [x] 1.1 `internal/itermapi`: write failing golden-byte tests for encoding `ListSessionsRequest`, `CreateTabRequest` (window, tab index, `Custom Command`/`Initial URL` properties as JSON strings), `VariableRequest` set/get, `CloseRequest` (sessions + force) and `ActivateRequest` (session, select tab, order window front), plus decoding of their responses, a non-OK status and a top-level `error`, using the field numbers in design D3
- [x] 1.2 `internal/itermapi`: write failing tests against a fake websocket server on a short `t.TempDir()` Unix socket that assert the `api.iterm2.com` subprotocol and cookie/key/advisory-name headers, request/response id matching, and context-deadline cancellation
- [x] 1.3 `internal/decidelaunch`: write failing table tests with a fake iTerm2 client for each scenario in `specs/board-decision-page/spec.md`: first launch creates a tab at the Argus tab index + 1 and activates it; relaunch with a remembered session creates at the old index then closes the old one; relaunch after restart finds the `user.argusBoard` tagged session in the Argus window; and fallback to the existing flow with the original URL for not-darwin, no `ITERM_SESSION_ID`, no plugin, auth failure, Argus session missing, RPC error and deadline exceeded
- [x] 1.4 `internal/decidelaunch`: write a failing test that the iTerm2 success path never calls the default-browser reuse or fallback, and that no log line or recorded argv contains the ticket
- [x] 1.5 Confirm every acceptance criterion in design.md has a failing test (Prove-It)

## 2. iTerm2 API client

**Depends on:** Stage 1

- [x] 2.1 Create `internal/itermapi` with a minimal protobuf wire encoder and decoder over `encoding/binary` varints for the six request/response pairs
- [x] 2.2 Implement the transport: `coder/websocket` dial through an `http.Client` whose transport dials `~/Library/Application Support/iTerm2/private/socket` (path seam for tests), with headers and subprotocol per D3
- [x] 2.3 Implement auth via `/usr/bin/osascript` `request cookie and key for app named "Argus"` behind a seam, with a per-process cache cleared on auth rejection
- [x] 2.4 Expose the narrow `Client` interface (`ListSessions`, `CreateTab`, `GetVariable`, `SetVariable`, `CloseSessions`, `Activate`) with context deadlines on every call
- [x] 2.5 Make the stage 1 `itermapi` tests pass

## 3. Decide routing to the iTerm2 tab

**Depends on:** Stage 2

- [x] 3.1 Add eligibility checks to `decidelaunch.Open` (darwin, `ITERM_SESSION_ID` unique ID, plugin in an Applications folder or found by bundle id) behind seams, ahead of the existing AppleScript reuse
- [x] 3.2 Implement the D2 flow (find the Argus window and tab, find the board session by remembered ID then by tag, create, tag, close old, activate) within one ~1.5s context
- [x] 3.3 On any failure, continue to the unchanged existing flow with the original URL. Add `[decide] iterm` uxlog lines for success (elapsed) and each failure class, logged once per process per class, never the URL
- [x] 3.4 Make the stage 1 `decidelaunch` tests pass

## 4. Docs, verification and archive

**Depends on:** Stage 3

- [x] 4.1 Add gotchas (protocol 1.11 has no `load_url`, so replace-in-place instead of navigate; `Custom Command = "Browser"` is the browser profile marker; split rejected because it triggers the resize rerender kick; first-use permission prompts outlast the budget and fall back; field numbers pinned from `api.proto`) to the right `context/knowledge/gotchas/*.md`, and update `context/knowledge/index.md`
- [x] 4.2 Add a short note to the README Reference section on Decide opening in an iTerm2 browser tab and its prerequisites (plugin installed where iTerm2 finds it, Python API enabled)
- [ ] 4.3 Manually verify in iTerm2 on the target machine: first `o` opens the tab after Argus and focuses it, a second `o` replaces it in place, an Argus restart still reuses it, and moving the plugin away falls back to the browser
- [ ] 4.4 Run `make pre-pr` clean
- [ ] 4.5 Archive the change in this PR (`openspec archive add-iterm-decide-tab --yes`, then `openspec validate --all --strict`) and commit the archive and base-spec updates
