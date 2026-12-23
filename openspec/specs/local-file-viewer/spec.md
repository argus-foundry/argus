# Local file viewer

## Purpose

Allow Aaron to preview files shared by agents in the Argus web app and Decide over Tailscale.
## Requirements
### Requirement: Authenticated local file access

Argus SHALL serve read-only `GET /api/local-files/meta` and `GET /api/local-files/raw` on its existing listeners. Each request SHALL require an Argus Bearer token or an HttpOnly, SameSite Strict, viewer-scoped cookie. `POST /api/local-files/session` SHALL exchange an Argus Bearer token for a short-lived viewer session that follows token revocation. `DELETE /api/local-files/session` SHALL clear that viewer session on web logout. Decide's ticket exchange SHALL issue a separate viewer cookie that follows the origin-bound review session's expiry and revocation. Viewer routes SHALL refuse query-string tokens. Error responses SHALL provide a JSON `reason` and every file request SHALL log the requested path, outcome, and reason.

#### Scenario: Open a file in Decide

- **WHEN** a valid Decide session requests an allowed file
- **THEN** the request succeeds without an Argus API token

#### Scenario: Refuse an unauthenticated file request

- **WHEN** neither API authentication nor a valid Decide session is present
- **THEN** Argus returns 401 with a JSON reason

#### Scenario: Open a file from the Argus task view

- **WHEN** the web app exchanges its Bearer token for a viewer session
- **THEN** same-origin preview and download requests use the viewer cookie without adding a token to the URL
- **AND** revoking the originating token makes the cookie unusable

### Requirement: File access remains inside agent folders

Argus SHALL accept absolute and home-relative paths. It SHALL constrain reads to existing worktrees from any task, including archived tasks, task-scoped Claude scratch directories, Claude session scratchpads, known task-scoped Codex output directories, Argus artifact storage, and configured write folders. Argus SHALL resolve symlinks, refuse traversal or symlink escapes, and read only regular files. Argus SHALL refuse secret basenames and path segments, including when reached through a symlink.

A Claude session scratchpad SHALL be exactly `<temp>/claude-<uid>/s/<digits>/scratchpad`, under a trusted temporary base and the daemon user's uid. Its session id maps to no task, so it is not task-scoped: any scratchpad of this user is readable. No other path under `claude-<uid>/s` SHALL be allowed by this rule.

#### Scenario: View a file from an archived task

- **WHEN** the archived task's worktree still exists and contains a shareable file
- **THEN** the viewer can read the file

#### Scenario: Refuse an out-of-scope or secret file

- **WHEN** the requested path escapes an agent folder or matches a secret name
- **THEN** Argus returns 403 with the applicable reason

#### Scenario: Report an absent file

- **WHEN** a file inside an allowed folder has been removed
- **THEN** Argus returns 404 with a JSON reason

#### Scenario: View a file from a session scratchpad

- **WHEN** the requested file is inside this user's session scratchpad
- **THEN** the viewer can read the file

#### Scenario: Refuse a path beside a session scratchpad

- **WHEN** the requested path is another sibling under `claude-<uid>`, or a link leaving the scratchpad
- **THEN** Argus returns 403

### Requirement: File metadata and raw content

Metadata SHALL return `allowed`, `path`, `name`, `size`, `media_type`, `kind`, and `reason`. Preview kinds SHALL be image, pdf, markdown, text, html, and other. Files over 25 MiB SHALL report kind other with `too_large: true`. Raw responses SHALL use the appropriate MIME type, inline disposition, and nosniff. HTML and SVG SHALL carry a sandbox policy. Raw requests over 200 MiB SHALL return 413 with a JSON reason.

#### Scenario: Preview a document

- **WHEN** an authenticated browser requests a shareable document within the preview limit
- **THEN** it receives metadata and the bytes with the correct response headers

#### Scenario: Open a large file

- **WHEN** a file exceeds 25 MiB
- **THEN** the browser offers raw access instead of a preview, and raw access succeeds up to 200 MiB

### Requirement: Web task output paths open the file viewer

The Argus web terminal SHALL offer the shared viewer when Aaron activates an absolute or home-relative file path in agent output.

#### Scenario: Open a cited report

- **WHEN** an agent prints the full path to a shareable report and Aaron activates it in the task view
- **THEN** Argus opens the file modal on the report

### Requirement: Web Markdown previews render tables

The Argus web app SHALL render a Markdown pipe table (a header row followed by a delimiter row with the same number of cells) as a table, honoring center and right column alignment. An escaped pipe, or a pipe inside inline code, SHALL NOT divide cells. A table wider than the preview SHALL scroll inside its own box. Empty cells added to short rows SHALL be limited to 1,000 per document.

#### Scenario: Preview a report with a table

- **WHEN** Aaron opens a Markdown file containing a pipe table in the web app
- **THEN** the preview shows column headings and rows as a table
- **AND** the page does not scroll sideways

### Requirement: Web file viewer follows the app theme

In the Argus web app the file viewer, its details menu and Markdown previews SHALL use the app's theme colors, including when the system prefers a light color scheme. HTML and PDF previews SHALL keep their own document background.

#### Scenario: Open a Markdown file

- **WHEN** Aaron opens a Markdown file in the web app
- **THEN** the viewer and the rendered document share the app's surface and text colors

### Requirement: Configured write folders are readable

Argus SHALL allow every `sandbox.extra_write` entry of the live merged configuration, global and of every project, written as `~/...` or absolute. It SHALL NOT add the sandbox's temp roots. An entry naming a file SHALL allow that file only. Argus SHALL skip and log an entry that is relative, contains `..`, is missing, passes through a symlink below the home directory, a temp directory or a system alias, is neither a directory nor a regular file, is a direct child of `/`, is inside `/System`, or equals or contains the home directory, `~/.argus`, `~/.config`, `~/Library` or a system temp directory.

#### Scenario: Open a report in a configured folder

- **WHEN** `~/.sketch` is in `extra_write` and a path inside it is requested in either the `~/` or absolute spelling
- **THEN** the viewer can read the file

#### Scenario: Per-project entry

- **WHEN** a folder is listed only in a project's `extra_write`
- **THEN** the viewer can read files inside it

#### Scenario: Broad entry

- **WHEN** `extra_write` lists `/` or the home directory
- **THEN** that entry allows nothing and the skip is logged

### Requirement: deny_read applies to the viewer

Argus SHALL refuse any file under the sandbox's built-in read denials or under a `deny_read` entry, global or of any project, even inside an allowed folder. It SHALL check the written and the resolved path, without regard to letter case.

#### Scenario: Denied subfolder of an allowed folder

- **WHEN** a path under a `deny_read` entry is requested, directly, through a symlink or in another letter case
- **THEN** Argus returns 403

### Requirement: Secret variants are refused

Before matching secret names, Argus SHALL ignore trailing backup, date, number, compression and encryption suffixes, so a backup of a secret file is a secret file. A secret name followed by further dot suffixes SHALL also be refused unless the file is a document, image or source file. Names SHALL be matched after full Unicode case folding. A file of a data or script type, or with no extension, whose name contains a word ending in `credential(s)` or `secret(s)` SHALL be refused, as SHALL a `.json` file whose name starts with the word `auth`. Names marked `example`, `sample` or `template` are exempt from this word rule. The extensionless form applies to the file name only, and documents such as Markdown, HTML and source code are not matched by the word rule.

#### Scenario: Credential backup

- **WHEN** `credentials.prod-backup.json`, `auth.json.bak`, `secrets.prod.yml` or `server.key.old` is requested
- **THEN** Argus returns 403

#### Scenario: Ordinary document

- **WHEN** `secrets-management.md` or `auth.go` is requested in an allowed folder
- **THEN** the viewer can read it

