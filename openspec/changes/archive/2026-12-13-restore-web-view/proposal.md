## Why

Opening Argus web or returning from Takk Decide can drop the user into Tasks instead of the view they were using. Reopening the last tab and its selection lets the user continue where they left off.

## What changes

- Remember the active web tab and an eligible Projects or Tasks selection in browser storage.
- Reopen the tab alone when its saved selection is unavailable.
- Apply the same restoration when Takk’s existing “Back to Argus” link opens `/`.

## Capabilities

### New capabilities

### Modified capabilities

- `mobile-pwa` covers restoring the last tab and eligible selection on startup and on return from Decide.

## Impact

The SPA shell, Projects controller, service worker cache version and web tests.

## Non-goals

- TUI view changes. The TUI already restores the last tab.
- macOS view changes. This change uses browser storage and existing endpoints.
- Takk and the optional desktop web workspace.
