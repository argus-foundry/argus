## Why

The coordinator Board title highlights a count while the Board itself is already visible. The count needs emphasis while Plan is in front and the Board is hidden.

## What changes

- Show the open attention count as normal title text on Board and a blue pill on Plan.

## Capabilities

### New capabilities

None.

### Modified capabilities

- `coordinator-board` defines the count style on each surface.
- `hera-view` defines both titles in the coordinator Details region.
- `agent-view` defines focus styling for panes with a title count.

## Impact

This is a terminal presentation change in the coordinator Details region. Web and macOS present board attention through their own views and have no shared Plan and Board title.
