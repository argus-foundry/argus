## ADDED Requirements

### Requirement: Theme assets through the proxy

The Argus Decide route allowlist SHALL include the pinned Takk page's theme assets (`/decide/theme.js`, `/decide/themes.css`, `/decide/custom-themes.css`) as read-only GET/HEAD routes, so the proxied page renders with its theme. No other theme route SHALL be reachable through Argus.

#### Scenario: Themed page loads

- **WHEN** a browser loads `/decide` through the Argus REST listener
- **THEN** every stylesheet and script the page references, including the theme assets, returns 200 and the page carries a `data-theme` attribute

#### Scenario: Theme assets are read-only

- **WHEN** a client sends POST to a theme asset path
- **THEN** Argus answers 404
