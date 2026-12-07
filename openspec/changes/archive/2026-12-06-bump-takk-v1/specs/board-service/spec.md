## ADDED Requirements

### Requirement: Argus boards are not archivable in Takk

The embedded board SHALL NOT enable archiving of host boards, so no principal can archive an Argus role or task board and Decide offers no Remove board action for one. The Argus Decide proxy SHALL NOT forward Takk's board archive or unarchive routes. Argus board visibility SHALL remain driven by the Hera rail.

#### Scenario: Archive refused

- **WHEN** an archive of an Argus board is requested from the embedded Takk, even with the administrator credential
- **THEN** Takk refuses it and the board stays unarchived

#### Scenario: Proxy route closed

- **WHEN** a browser posts to a board's archive or unarchive route through Argus
- **THEN** Argus answers 404

## MODIFIED Requirements

### Requirement: Task kind publishing conflict is explicit

When Takk refuses to publish Argus's task kind because the key is managed in Takk Settings, Argus SHALL log an error that names Settings > Item types and leave the board unavailable. It SHALL NOT retry in a loop or stop the daemon. A conflict meaning "version already published" SHALL remain harmless.

#### Scenario: Key created in Settings

- **WHEN** the human created a kind with key `argus/task` in Takk Settings and the daemon starts
- **THEN** the board reports unavailable with a message naming Settings > Item types and the daemon keeps running
