## Why

File paths shared by an agent are useful when Aaron is at the Mac. The same paths only copy a local file URL in remote Decide, and the Argus web terminal has no file viewer.

## What changes

- Serve file metadata and bytes from approved agent folders through the authenticated Argus API.
- Use Takk's shared modal in embedded Decide and in the Argus web terminal.
- Teach agents how to share a viewable file through the builtin `argus-share-files` skill.

## Capabilities

### New capabilities

- `local-file-viewer` covers HTTP access, file policy, and the web task view.

### Modified capabilities

- `board-decision-page` opens local paths in the embedded file viewer.

## Impact

Argus REST, the web terminal, embedded Takk, and agent guidance. Approved in board decision #2391.
