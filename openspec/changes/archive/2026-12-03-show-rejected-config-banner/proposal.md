## Why

When the daemon rejects config.toml, agent commits can fail before users of the web or macOS app see the reason. The TUI and `argus doctor` already surface the rejection.

## What changes

- Show a persistent config rejection warning in the web SPA/PWA and the main macOS window.
- Clear the warning when a later config snapshot shows no rejection.

## Capabilities

### Modified capabilities

- `agent-git-policy` adds the web and macOS warnings for rejected config.

## Impact

The existing config snapshot supplies the warning to both clients. The API already allows device tokens to read that snapshot.
