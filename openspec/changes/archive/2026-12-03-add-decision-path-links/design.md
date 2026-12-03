## Context

Decide and the workspace coordinator board render local references supplied by board authors and responders. Their existing payloads provide no home-directory field. Chromium on macOS blocks a click from the HTTP shell to a local file URL and reports “Not allowed to load local resource.”

## Goals / Non-goals

Make it quick to copy a written path or move its file URL into the browser address bar. TUI and native macOS actions remain named follow-ups.

## Decisions

- **Render local references in the existing text views.** Recognize bare or quoted absolute POSIX paths and home-relative paths. Preserve terminal punctuation, literal code formatting, HTTP(S) reference behavior and Decide's annotation text projection. Use DOM nodes for board text and keep action labels out of that projection.
- **Generate encoded file URLs in the browser.** Prefix absolute paths with the local file scheme and encode individual segments so spaces, Unicode, percent signs, fragments, and query characters remain part of the path. Expand a home-relative reference only from an existing absolute home value. With the current payloads, retain its original form and offer Copy path.
- **Use the browser's clipboard as the HTTP(S) handoff.** Keep the encoded URL on the link for the browser's native link affordances. An HTTP(S) click copies the URL and reports that it can be pasted into the address bar. Copy path uses the path itself. When automatic clipboard access fails, provide selectable text for manual copy.
- **Use the same renderer in both web views.** The operator's browser and OS decide whether the local file is reachable. Rendering and copying a reference require no filesystem access or new API action.

## Risks / Tradeoffs

A copied path points to the machine that owns the cited files. A phone may only be able to copy it. Browser policy can also block clipboard access, so the manual copy affordance remains available.

## Migration plan

Ship the browser asset with both views and bump the original shell service-worker version.
