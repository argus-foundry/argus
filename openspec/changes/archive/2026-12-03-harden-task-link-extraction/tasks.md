## Implementation

- [x] Add shared extractor regression tests for a screenshot-shaped terminal blob, valid short labels, malformed Markdown and OSC 8 destinations, Unicode whitespace, encoded spaces, and URL/label length limits.
- [x] Update extraction to reject bad destinations before the bare fallback and use the destination as the label when the Markdown label is unsuitable. Preserve ANSI formatting handling, deduplication, and stable PR-first ordering.
- [x] Add an API regression for the shared output and verify the TUI, PWA, workspace, and macOS consume it without independent parsing changes.
- [x] Document the extraction ordering gotcha and pass focused tests, including under the race detector.
- [x] Run the full Go race and coverage gate (passed on retry at 88.5% filtered coverage).
