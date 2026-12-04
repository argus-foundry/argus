## Context

The TUI obtains a one-time launch ticket and opens a URL with the ticket in a fragment. Decide supports selecting another board in the current document and stores unsent editor state in that document.

## Goals / Non-Goals

- Raise an existing same-origin `/decide` tab in the default browser and apply the requested board and item without replacing the document.
- Keep the standard opener available on every platform and keep browser scripting out of the UI thread.
- Native macOS app and web notification entry points remain a separate parity follow-up if those clients add a native Decide launch.

## Decisions

- Use macOS Launch Services through `NSWorkspace` to resolve the default URL handler and AppleScript to control Safari or a browser using the Chromium scripting dictionary. The tab must match the target origin and exact path. Including the scheme keeps the credential handoff on the target origin.
- Set only the matched tab's fragment to carry the ticket and target query. Decide strips the fragment with `replaceState` before exchange and updates the displayed query in the same document. Both initial loads and in-document launches consume the same ticket, session and board visibility contracts.
- Serialize an in-document launch behind an outstanding board mutation. Use the normal startup path for the closed confirmation screen if the browser could not close the tab.
- Use one 1.5-second deadline and fall back through the unchanged opener. Log permission denial once per process and keep URL credentials and script diagnostics out of logs.

## Risks / Trade-offs

- An already-open page from before this change needs a reload before it can receive in-document launches. Fresh tabs and browser fallbacks use the existing launch URL.
- A browser fork with a different scripting dictionary falls back through the standard opener. macOS may show an automation permission prompt on the first attempt.
