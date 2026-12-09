## ADDED Requirements

### Requirement: Strip escaped line endings from extracted URLs

The extractor SHALL remove trailing literal line-ending markers (`\n` or `\r\n`, written as backslash-letter sequences) from URL candidates before truncation checks, deduplication, and PR classification. It SHALL NOT decode percent escapes or unescape arbitrary terminal text. Existing raw candidate length, whitespace, and control character checks SHALL still apply. The normalized URL SHALL be used as the destination and as the label when no valid Markdown label is available.

#### Scenario: Escaped PR URL duplicates a clean URL

- **WHEN** terminal output contains both `https://github.com/thanx/connex/pull/343` and that URL followed by literal `\n`
- **THEN** exactly one link is returned, with the clean destination and the PR flag set, regardless of which spelling occurs first

#### Scenario: Escaped CRLF on a labeled URL

- **WHEN** a valid Markdown link destination ends with literal `\r\n`
- **THEN** the line-ending marker is removed and the valid Markdown label is kept

#### Scenario: Encoded line-ending bytes are part of a destination

- **WHEN** a URL ends with percent-encoded bytes such as `%0A` or `%5Cn`
- **THEN** those bytes remain in the extracted destination

#### Scenario: Escaped line ending does not hide truncation

- **WHEN** a candidate ends in an ellipsis followed by a literal line-ending marker
- **THEN** the candidate is still rejected as truncated
