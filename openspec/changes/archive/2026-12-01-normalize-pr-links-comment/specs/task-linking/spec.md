## ADDED Requirements

### Requirement: Show one extracted link per GitHub pull request

The shared terminal-output link extractor SHALL return one link per public
GitHub pull request, identified by the case-insensitive owner and repository
and the PR number. The link destination SHALL be the base HTTPS PR URL with
any trailing path, query, and fragment removed. This normalization applies
to `github.com` URLs with no user information or explicit port. A Markdown
label SHALL take precedence over a bare URL label for the same PR. A bare
URL label SHALL use the base PR URL. All other links SHALL retain their
existing deduplication by exact URL.

#### Scenario: A PR and multiple comments appear in terminal output

- **WHEN** output contains the base URL for a PR and multiple
  `#issuecomment-…` URLs for the same PR
- **THEN** the result contains one entry that opens the base PR URL

#### Scenario: A comment link is the only reference to its PR

- **WHEN** output contains a Markdown link to a GitHub PR comment with no
  separate base URL
- **THEN** the result contains the base PR URL with that Markdown label

#### Scenario: Pull requests and unrelated links remain individually available

- **WHEN** output contains different PRs and non-PR URLs with different fragments
- **THEN** each distinct PR and each distinct non-PR URL has its own entry
