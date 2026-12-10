# Normalize pull request links from terminal output

## Why

A pull request and its GitHub comment URLs each occupy a row in Open Link.
A session that prints several comments can fill the picker with rows for one PR.

## What changes

The shared terminal URL extractor groups public GitHub PR URLs by owner,
repository, and PR number. The row opens the base PR URL, even when the only
source URL is a comment permalink. The first Markdown label takes precedence
over a bare URL label, as it does for exact duplicates today.

## Impact

Both TUI pickers and the web and macOS views receive the normalized list through
the existing extractor or task links endpoint. The change applies to links
extracted from terminal output.
