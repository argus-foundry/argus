## Why

Takk v0.7.0 adds web themes to its Decide page. Argus pins v0.6.0 and serves Decide through a fixed route allowlist, so the new theme assets would 404 even after a bump. Separately, the embedded board's default port 7745 is already held by Plannotator's daemon on the author's Mac, so a default build can never start its board there.

## What changes

- Bump the pinned Takk module to v0.7.0.
- Allow the three new Decide assets (`/decide/theme.js`, `/decide/themes.css`, `/decide/custom-themes.css`) through the Decide proxy allowlist. v0.7.0's embedded Decide page has no theme read/write route (the Settings page that saves themes is not mounted in embedded mode), so nothing else is allowed.
- Add `[board] theme` to config and pass it as `embed.Options.Theme` (the initial theme; Takk keeps its own saved choice in `~/.argus/takk/config.toml`).
- Change the default `[board] port` from 7745 to 7746. An explicit port keeps working.

## Capabilities

### Modified capabilities

- `board-service`: new default port and the `theme` setting.
- `board-decision-page`: the proxied page's theme assets are reachable.

## Non-goals

- A theme picker in Argus's own UI; custom (derived TOML) themes; macOS or TUI changes (the TUI and macOS app never render Decide).
