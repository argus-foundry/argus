# Normalize escaped line endings in terminal links

## Why

The Open Link picker can show the same GitHub pull request twice when one occurrence ends in a literal backslash-n. The suffixed copy is treated as a different URL and loses the PR indicator.

## What changes

Strip trailing literal LF and CRLF escape markers from URL candidates in the shared terminal link extractor before checking for truncation, deduplicating, and classifying pull requests. Keep percent-encoded URL data and existing rejection rules; do not unescape arbitrary text.

## Frontend parity

The TUI and the REST links endpoint already use the shared extractor. The web/PWA, desktop web workspace, and macOS already consume that endpoint, so they inherit the fix without client or wire format changes.
