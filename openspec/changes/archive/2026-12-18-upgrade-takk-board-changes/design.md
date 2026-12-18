## Context

Takk owns comparison history, read state, decision reopening and redaction. Argus checks board ownership and resident approvals, projects Takk items for its native clients and exposes a fixed list of Takk browser routes.

## Goals / non-goals

- Show change highlights, prior answers and reviewer redaction in embedded Decide, including the web Projects pane and Decide opened from the TUI.
- Follow-up for native TUI and macOS board panes: render comparison history and redaction markers, show stale answers and expose the reviewer redaction action through their native board data paths.

## Decisions

- Send the optional inputs through Takk's revision-checked update path. Keep the Argus ownership and resident approval guards. For redaction of an existing comparison, omit the authored fields in the patch so Takk can redact a closed item without editing current content. Let Takk validate notes, reopening and redaction.
- Serve `/decide/changes.js` through the existing asset policy. Forward the comparison GET and item PATCH with the existing browser-session scope and stripped bearer credentials. Takk's browser-session handler requires CSRF and allows the human redaction operation.

## Risks / trade-offs

- Takk upgrades the board store on start. Use the existing Iris deploy hooks to back up board data and verify the running listener after restart.
- Takk can redact copies it owns in comparison history, receipts and inbox summaries. Text already delivered in an Argus Hera message or agent transcript is outside that operation.
