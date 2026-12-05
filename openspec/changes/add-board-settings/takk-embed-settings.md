# Takk-side spec: embed exports the Settings page

Target project: `github.com/argus-foundry/takk`. Release: next minor after v0.7.0 (v0.8.0 per its `RELEASE.md`). Purely additive: with the new option unset, behavior is byte-identical to v0.7.0. Written against v0.7.0 source; paths are in that tree.

## 1. Why

`api.MountSettings` (`internal/api/settings.go`) is only called by `cmd/takk/serve.go`. `embed` hosts (Argus) cannot mount the Settings page, and the Decide gear link appears only when `GET /settings` is registered on the mux (`mountPageAssets` in `internal/api/decide.go`). The embedding host needs the same page, backed by its own settings store.

## 2. `embed` API (package `embed`, file `embed/embed.go`)

```go
// Re-exports (type aliases, so the page's JSON shape is unchanged).
type (
    SettingsBackend = api.SettingsBackend   // Read(ctx) (SettingsView, error); Update(ctx, map[string]json.RawMessage) (SettingsView, error)
    SettingsView    = api.SettingsView
    SettingField    = config.SettingField
    SettingOption   = config.SettingOption
)

// Setting field types the page understands (today only string literals inside internal/config).
const (
    SettingText    = "text"
    SettingInteger = "integer"
    SettingBoolean = "boolean"
    SettingChoice  = "choice"
    SettingList    = "list"
)

// Error sentinels so a host backend's errors map to the page's HTTP statuses.
var (
    ErrInvalid  = board.ErrInvalid   // 400 "invalid"  (message shown on the page)
    ErrForbidden = board.ErrForbidden // 403
    ErrConflict = board.ErrConflict  // 409
)

// SettingsPage enables the Settings page for an embedded host.
type SettingsPage struct {
    // Owner is the human principal ID allowed to read and change settings.
    // Required. It must equal the HumanID the host passes to Bootstrap.
    Owner string
    // Backend supplies and stores the settings. Required.
    Backend SettingsBackend
}

type Options struct {
    // ...existing fields unchanged...

    // SettingsPage, when non-nil, mounts Takk's Settings page backed by
    // Backend. Nil (the default) mounts nothing and Decide shows no gear link.
    SettingsPage *SettingsPage
}
```

`New` MUST return an error when `SettingsPage != nil` and `Owner` is empty/not a valid principal ID (reuse `validPrincipal`) or `Backend` is nil. `Options.Settings` (the existing `board.Settings`) is unrelated and unchanged; the new field is named `SettingsPage` to avoid the collision.

The backend is passed to `New` before the `*Server` exists, so a host that needs `Server.SetTheme` inside `Update` binds it late. Document this in the `SettingsPage` doc comment. Every call the page makes happens after `New` returns and the host starts serving, so late binding is safe.

## 3. Wiring

In `internal/server/server.go` `newServer` (embedded construction path used by `server.New`), after the mux is built and `appearance.Store` is set, when a settings page is configured call:

```go
api.MountSettings(mux, service, page.Owner, page.Backend, appearance)
```

`server.New` gains a parameter (or a small options struct) carrying the `SettingsPage`; `NewLocal` (standalone CLI) keeps passing nothing, since `cmd/takk/serve.go` mounts its own backend afterwards and MUST keep doing so (no double mount: `embed.New` never receives a page from the CLI).

## 4. Routes mounted (exactly those of `MountSettings`, unchanged)

| method + path | purpose |
|---|---|
| `GET /settings` | HTML page |
| `GET /settings/settings.js` | page script |
| `GET /settings/settings.css` | page styles |
| `GET /api/v1/settings` | `SettingsView` JSON via `Backend.Read` |
| `PATCH /api/v1/settings` | body is a JSON object of changed keys to raw values, passed verbatim to `Backend.Update`; reply is the new `SettingsView` |
| `DELETE /api/v1/settings/themes/{theme}` | custom-theme delete (existing behavior; mounted but the host may ignore it) |

The page also loads `/decide/theme.js`, `/decide/themes.css`, `/decide/custom-themes.css`, `/decide/style.css`, `/decide/transport.js` which embedded Takk already serves. The Decide gear link then appears automatically (per-request check on `GET /settings`). No change to `decide.html`.

## 5. Auth expectations (unchanged `MountSettings` behavior, now a contract)

- Data routes require a human **browser session cookie** (`board_review`), pass `checkBrowserRequest` (CSRF header and `Origin` match on PATCH/DELETE; `TrustedOrigins` / `TrustForwardedHeaders` honored exactly as for Decide responses), and `session.PrincipalID == Owner && session.CanRespond`.
- No session: 401. Wrong principal or `CanRespond` false: 403. Administrator/integration bearer tokens do NOT satisfy these routes (they are browser-only). State this in the spec so hosts know the proxy only needs to forward the cookie.
- Responses carry `Cache-Control: no-store`.
- Page asset routes (`GET /settings*.js|css|html`) are public static like Decide's, theme-stamped by `appearance`.

## 6. View semantics the host relies on (document as the embed contract)

- `fields[].type` in {`text`,`integer`,`boolean`,`choice`,`list`}; `choice` needs `options`.
- A field keyed `theme` is special: Takk replaces its `options` with the built-in themes, `System` and installed custom themes, and resets an unknown `value` to `default`. Hosts SHOULD return such a field and validate `PATCH` of it with `Server.SetTheme` (rejects unknown ids with an `ErrInvalid`-wrapped error).
- `fields[].unavailable` (non-empty string) disables the input and shows the string as the reason. `requires_restart` shows "Requires restart". `restart_pending` is carried through.
- `SettingsView.restart_command` non-empty shows the restart banner with `restart_message`. Standalone-only view fields (`domain_*`, `service_*`) stay `omitempty` and unset for embedded hosts, which hides those page blocks (add a test asserting the page markup/JS hides them when absent, or fix if they render).
- `Backend.Update` receives only changed keys; it MUST return the full updated view. An error wrapping `ErrInvalid` becomes a 400 with the message shown inline.

## 7. Tests Takk should have

Embedded (`embed/settings_test.go`, fake backend recording calls):

1. Nil `SettingsPage`: `GET /settings` and `GET /api/v1/settings` return 404; Decide HTML has no gear link (regression of v0.7.0 behavior).
2. Non-nil page: `GET /settings` 200 `text/html` and assets 200 with the existing content types; Decide HTML now contains `id="settings-link"`.
3. `New` errors for empty `Owner`, invalid `Owner`, nil `Backend`.
4. Auth matrix on `GET`/`PATCH /api/v1/settings`: no cookie 401; session for another principal 403; owner session without `CanRespond` 403; owner session 200. Admin bearer token alone 401/403.
5. `PATCH`: missing/wrong CSRF 403; missing/foreign `Origin` 403; with a `TrustedOrigins` proxy origin and `TrustForwardedHeaders`, PATCH through the proxy origin 200.
6. Backend plumbing: PATCH body `{"port":7800}` reaches `Update` as `map[string]json.RawMessage{"port":"7800"}`; backend `ErrInvalid` becomes 400 with the message; other errors become 500 without leaking text; the returned view is passed through.
7. Theme field: view with a `theme` choice field gets built-in + `system` + an installed custom theme options; unknown value falls back to default; PATCH `theme` calling `Server.SetTheme` changes the next `/decide` page's theme (late-bound backend works).
8. Embedded view with only `fields` set renders no domain/service blocks (browser or DOM-level check).
9. Race: concurrent `PATCH` and `SetTheme` under `-race`.
10. Chromium e2e (`TAKK_E2E_BROWSER=1`): embedded host with a fake backend; open Decide, click the gear, change a field, see the restart banner when `restart_command` is set, `unavailable` field is disabled with its reason.
11. Standalone CLI regression: existing `cmd/takk` settings tests pass unchanged (no double mount).

## 8. Release notes and docs

- `RELEASE.md` `## v0.8.0`: "Embedded hosts can mount the Settings page with `embed.Options.SettingsPage` and their own `SettingsBackend`."
- Embed docs/README "Host the service": a short subsection with the option, the owner/principal rule, the late-binding note and the routes a reverse proxy must forward (section 4 table; omit `DELETE .../themes/*` if the host has no theme installer).
- Takk `openspec`: new change `embed-settings-page` with the requirements above, archived in the same PR.
- Release steps per `RELEASE.md`: validate, `make build test vet`, `TAKK_E2E_BROWSER=1 make e2e`, tag, `go mod download -json` check. Tell Argus the exact tag so it runs `make takk-bump VERSION=<tag>`.
