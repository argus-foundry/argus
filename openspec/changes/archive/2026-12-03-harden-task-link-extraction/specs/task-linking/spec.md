## MODIFIED Requirements

### Requirement: Extract followable URLs from terminal output

The system SHALL extract unique http and https URLs from raw terminal output that may contain ANSI escape sequences, markdown links, or OSC 8 hyperlinks. Markdown links SHALL use their trimmed display text only when it is nonempty, fits on one line, contains no control characters, does not span terminal cursor movement, and is at most 120 Unicode code points after trimming. Otherwise, a valid destination SHALL appear as a URL-only entry. Bare URLs SHALL use the URL itself as the label. The extractor SHALL strip terminal formatting before matching, deduplicate identical URLs, and present the distinct schemes and forms uniformly.

#### Scenario: Markdown link and bare URL together

- **WHEN** output contains a markdown link and a separate bare URL
- **THEN** both are returned, the markdown link uses its display text as its label, and the bare URL uses itself as its label

#### Scenario: Same URL appears as both a markdown link and a bare URL

- **WHEN** the same URL appears once in markdown form and once bare
- **THEN** only one link is returned, keeping the markdown display text as its label

#### Scenario: ANSI formatting embedded in or around a URL

- **WHEN** color codes appear in the middle of a URL and cursor-movement sequences follow it
- **THEN** the color codes are removed so the URL stays intact, and the cursor movement prevents unrelated trailing text from merging into the URL

#### Scenario: OSC 8 hyperlink with separate display text

- **WHEN** output contains an OSC 8 hyperlink whose target URL differs from its visible display text
- **THEN** the embedded target URL is extracted and the display text is not spliced into it

#### Scenario: Terminal blob is not a Markdown label

- **WHEN** a valid Markdown destination is preceded by a label that spans lines or cursor movement, contains a control character, or exceeds 120 Unicode code points after trimming
- **THEN** the destination appears once as a plain URL and none of the candidate label text is shown

#### Scenario: Short human-readable label is kept

- **WHEN** the display text is ` PR details `
- **THEN** the label is `PR details` and the destination is unchanged

### Requirement: Reject incomplete or malformed extracted URLs

The system SHALL exclude URLs that are still being typed or are otherwise not safely openable: truncated URLs, URLs with no host, URLs whose host has no valid top-level domain, and hosts with a leading or trailing dot, and destinations containing literal Unicode whitespace or control characters or exceeding 4,096 bytes. Whitespace delimiting a bare URL is not part of the destination; percent-encoded spaces remain valid. A rejected explicit destination SHALL NOT be recovered as a bare URL by chopping it at whitespace or a control character. The system SHALL accept IPv4 literals, the literal `localhost`, multi-label TLDs, and IDN punycode TLDs. Trailing punctuation that is not part of the URL SHALL be stripped.

#### Scenario: Truncated URL is excluded

- **WHEN** a URL ends in an ellipsis (unicode `…` or a trailing `...`)
- **THEN** that URL is not returned, while other complete URLs in the same content still are

#### Scenario: Host without a valid TLD is excluded

- **WHEN** a URL has no dot in its host, a one-character TLD, a numeric-only TLD, or no host at all
- **THEN** that URL is not returned

#### Scenario: Special hosts and trailing punctuation

- **WHEN** content contains a `localhost` URL, an IPv4-literal URL, or a URL followed by trailing punctuation
- **THEN** the localhost and IPv4 URLs are returned and the trailing punctuation is stripped from the returned URL

#### Scenario: Malformed explicit target is not salvaged as a prefix

- **WHEN** a Markdown or OSC 8 destination contains literal whitespace or control characters
- **THEN** neither the malformed target nor its before-whitespace prefix is emitted from that occurrence

#### Scenario: Incomplete OSC target is excluded

- **WHEN** an OSC 8 tag is cancelled, interrupted, or missing its terminator
- **THEN** its partial destination is not returned as a bare URL

#### Scenario: Encoded space and ordinary separators

- **WHEN** a bare URL containing `%20` is followed by a Unicode whitespace separator and prose
- **THEN** the URL is returned intact, without the separator or prose

#### Scenario: Excessively long destination is excluded

- **WHEN** a destination exceeds 4,096 bytes
- **THEN** it is not shown, opened, or copied via the link picker
