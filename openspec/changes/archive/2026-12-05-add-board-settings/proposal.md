## Why

The embedded Takk board has settings but no way to change them short of hand-editing `~/.argus/config.toml`. Takk ships a Settings page, but only the standalone CLI mounts it, so the embedded Decide page has no theme picker and no gear link. Aaron's rule: Argus decides how Argus shows things, but most of Takk's settings live in Takk. So Takk stores and owns its settings (theme, display name, anything it adds) in its own data directory exactly as standalone does, and Argus only turns the page on, lets it through the Decide proxy, links to it, and contributes the one setting Argus owns: the board listener port.

## What Changes

- **Takk side (separate project, worker 10c, new release):** the `embed` package exports the Settings page behind an option, with a way for the host to add its own fields. Argus does not specify or build this.
- **Argus side (this change, implemented after that release):**
  - Bump the Takk pin (v0.8.1) and enable the embedded Settings option.
  - Allow `/settings`, its assets and `GET/PATCH /api/v1/settings` through `takkDecideRoute`, with the same human-session auth as `/decide`, including over Tailscale.
  - Add the board **port** as a restart-required host field (Argus-owned: persisted in Argus config, never applied live, Argus never restarts the daemon). If the Takk release ships no host-field hook, the port stays config.toml-only and this is stated in the Non-Goals.
  - Link to the page from Argus Settings (TUI and web).
- Takk owns theme and display name. `[board] theme` stays only the initial default (unchanged 10a rule: a theme Takk saved wins).
- No theme/name rows in Argus and no precedence flip.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `board-service`: embedded Settings page mounted, port as a restart-required host field, Settings routes through the Decide proxy.
- `settings-view`: a Board category with a pointer row.

## Impact

- **Blocked on** the Takk embed-settings release (worker 10c). Argus code starts only after it is out and the Takk tag is known.
- Code (Argus, later): `go.mod` pin via `make takk-bump`, `internal/daemon/board.go`, `internal/config` + `internal/db/config.go` (port kv layer, if host fields land), `internal/api/decisions_takk.go`, `internal/tui/settings*.go`, `internal/api/static` + `sw.js` (`SW_VERSION`), README, gotchas.

## Non-Goals (named follow-ups)

- Argus does not duplicate Takk's fields: the TUI and web Settings only link to the page.
- **Native macOS** has no Board settings control (follow-up: open the page from the macOS board surface).
- Remote TUI (`--remote`) gets at most the same pointer row.
- A deep link that lands on `/settings` straight from a Decide ticket (today: open Decide, then the gear).
- Applying a port change live or restarting the daemon automatically.
- Mirroring Takk-owned settings into Argus config.
