## Why

The coordinator envelope shows attention for actions and FYIs, but the next-needs-input hopper deliberately restricts board candidates to decisions. Aaron therefore cannot cycle through all coordinators whose envelopes request attention.

## What changes

- Make board jump eligibility use the same attention predicate as the envelope, including blocking actions, ready actions, decisions and FYIs.
- Preserve worker and coordinator own needs-input signals, exact coordinator selection, folding, cycling and excursion behavior.
- Document frontend parity and replace the obsolete rail exclusion gotcha.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `hera-view`: Align board jump candidates with envelope attention.

## Impact

Shared board jump predicate and TUI rail tests; no binding or REST contract changes. macOS has Shift+Cmd+J for task needs-input but lacks board attention: named follow-up `mac-board-attention-hopper`. Web has no equivalent hopper: named follow-up `web-board-attention-hopper`. Both remain outside this TUI correction.
