## ADDED Requirements

### Requirement: Playground repository creation

The system SHALL create, on request, a local git repository at `~/.argus/playground/argus-tour` containing the embedded demo content, committed once on branch `main` by a fixed tour author with commit signing disabled in the repository's local config, and with no git remote configured. Creation SHALL be idempotent: an existing healthy playground SHALL be left unchanged.

#### Scenario: Fresh creation

- **WHEN** `argus playground create` runs and no playground exists
- **THEN** the repository exists with one commit on `main`, contains `TOUR.md` and a Go module whose tests fail, and `git remote` lists nothing

#### Scenario: Re-running create

- **WHEN** `argus playground create` runs and a healthy playground already exists
- **THEN** no file or commit in it changes

#### Scenario: No signing prompt

- **WHEN** the playground is created on a machine whose global git config enables commit signing
- **THEN** the initial commit is made unsigned and no signing program is invoked

### Requirement: Playground project registration

Creating the playground SHALL register it as an Argus project flagged `playground`, named `argus-tour`, or `argus-tour-2` (and so on) when a non-playground project already uses that name. Project payloads SHALL include the `playground` flag, and the Settings project list SHALL badge playground projects.

#### Scenario: Registered and badged

- **WHEN** the playground has been created
- **THEN** a project flagged `playground` points at its directory and the Settings project row shows a playground badge

### Requirement: Playground isolation

Tasks in the playground project SHALL use the normal worktree machinery. Pull-request actions on playground tasks SHALL report that the playground has no remote and SHALL perform no network operation.

#### Scenario: PR action on a playground task

- **WHEN** the user invokes open-PR on a playground task
- **THEN** a notice says the playground has no remote and no git push or GitHub call is made

### Requirement: Playground reset and removal

`argus playground reset` SHALL recreate the repository from the embedded content and SHALL refuse while any playground task has a running session. `argus playground remove` SHALL, after confirmation, delete every playground task through the normal task delete path, then the project row and the repository directory. The REST API SHALL expose creation and removal at `POST /api/playground` and `DELETE /api/playground`.

#### Scenario: Reset refused while running

- **WHEN** reset is requested while a playground task's session is running
- **THEN** reset is refused with a message naming the running task, and nothing is deleted

#### Scenario: Remove cleans everything

- **WHEN** remove is confirmed
- **THEN** no playground task, worktree, branch, project row, or repository directory remains
