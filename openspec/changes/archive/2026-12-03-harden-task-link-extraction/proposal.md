# Keep terminal text blobs out of the task link picker

## Why

The TUI Open Link picker can display a large fragment of terminal output as a link label. Markdown extraction currently accepts an unbounded label, even across lines and terminal cursor movement. A label and a link destination are different: a useful short label can contain spaces, but a destination cannot contain literal whitespace.

## What changes

- Drop oversized, multiline, or control-containing labels; keep a clean destination as a plain URL rather than hiding a useful link.
- Reject malformed or oversized destinations instead of turning them into misleading clickable prefixes. Keep ordinary URL delimiters and percent-encoded spaces working.
- Apply the rules in `internal/links`, shared by the TUI and REST. Web (PWA and workspace) and macOS consume the REST results; no client-specific behavior or wire changes are needed.

## Non-goals

No changes to terminal click gestures, stored terminal output, keybindings, PR ordering, or the URL used for opening/copying an accepted link.
