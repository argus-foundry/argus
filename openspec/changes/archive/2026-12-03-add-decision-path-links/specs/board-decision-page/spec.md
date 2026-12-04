## ADDED Requirements

### Requirement: Local paths are actionable in Decide

The Decide page SHALL identify absolute and home-relative local paths in rendered decision, FYI and action bodies, option summary and tradeoffs, and rendered notes. It SHALL preserve ordinary text and current link, code and annotation behavior. An absolute path SHALL have a file URL with individually encoded path segments and a Copy path action. A home-relative path without a known absolute home SHALL offer Copy path with the original text.

#### Scenario: Copy an absolute screenshot location

- **WHEN** a card contains `/Users/aaron/.sketch/qa/bp-search-scope/`
- **THEN** the path has a file URL and a Copy path action

#### Scenario: Open from an HTTP page

- **WHEN** an operator activates a file link on an HTTP(S) Decide page
- **THEN** the browser copies the encoded file URL and tells the operator to paste it into the address bar

#### Scenario: Home is unavailable

- **WHEN** a note cites `~/Screenshots/shot.png` and the page has no absolute home value
- **THEN** the operator can copy the written path

#### Scenario: Clipboard is blocked

- **WHEN** the browser refuses an automatic copy
- **THEN** Decide presents selectable text for manual copy
