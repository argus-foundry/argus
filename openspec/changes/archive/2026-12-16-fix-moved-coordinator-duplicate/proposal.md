## Why

Re-parenting a pinned coordinator leaves two visible rows for the same task in Projects. The stored pin places the child at the top level even though the parent has a bridging role for it.

## What Changes

- Show the moved coordinator and its agents under the parent bridge in the TUI and web Projects trees.
- Apply this placement as soon as a roster is read, including moves already stored in the database.

## Capabilities

### Modified Capabilities

- `hera-view` covers root placement when a child coordinator still has a stored pin.

## Impact

The TUI rail and web Projects builder use the canonical worker bridge when assigning pinned roots. The macOS tree already partitions bridged teams from roots using the roster’s bridge fields.
