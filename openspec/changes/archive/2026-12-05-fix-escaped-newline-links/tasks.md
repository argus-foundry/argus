## Implementation

- [x] Add shared extractor regression tests for clean/escaped duplicates in both orders, Markdown labels, OSC 8 targets, encoded endings, and truncation.
- [x] Normalize trailing literal line endings in the shared extractor before deduplication and PR classification.
- [x] Document the extraction-ordering gotcha and verify existing frontend consumers inherit the fix.
- [x] Run targeted Go tests and the project test suite.
- [x] Archive this change and update the base spec before merge.
