## MODIFIED Requirements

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

## ADDED Requirements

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
