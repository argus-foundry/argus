## ADDED Requirements

### Requirement: Web and macOS rejected config warning

The web SPA/PWA and the native macOS app SHALL show a persistent warning whenever a successful daemon config snapshot reports a non-empty `ConfigFileError`. The warning SHALL say that config.toml was rejected, include the daemon's load error as literal text, and explain that Argus is using defaults with config overrides ignored and agent commit signing blocked. The warning SHALL remain visible in the main app while navigating tasks and SHALL have no dismiss action. Each client SHALL recheck the configuration while open.

#### Scenario: Config rejected on connect or refresh

- **WHEN** an authenticated client receives a config snapshot with a non-empty `ConfigFileError`
- **THEN** it shows the warning and renders any markup characters in the load error as literal text

#### Scenario: Known rejection survives a failed request

- **WHEN** a config request fails after the client has shown the warning
- **THEN** the client retains the warning

#### Scenario: Config loads on a later refresh

- **WHEN** a later successful config snapshot reports an empty or absent `ConfigFileError`
- **THEN** the client clears the warning
