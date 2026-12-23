## ADDED Requirements

### Requirement: Web Markdown previews render tables

The Argus web app SHALL render a Markdown pipe table (a header row followed by a delimiter row with the same number of cells) as a table, honoring center and right column alignment. An escaped pipe, or a pipe inside inline code, SHALL NOT divide cells. A table wider than the preview SHALL scroll inside its own box. Empty cells added to short rows SHALL be limited to 1,000 per document.

#### Scenario: Preview a report with a table

- **WHEN** Aaron opens a Markdown file containing a pipe table in the web app
- **THEN** the preview shows column headings and rows as a table
- **AND** the page does not scroll sideways
