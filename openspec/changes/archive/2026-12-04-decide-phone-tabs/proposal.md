## Why

On narrow phones the Decide tabs overflow, clipping Tasks and making the full strip hard to scan and tap.

## What changes

- Fit all five complete labels and their nonzero badges in a single row at 360 and 390 CSS pixels.
- Hide zero badges at phone widths while preserving accessible counts.
- Move the phone's deferred-items toggle into the overflow sheet and keep it reachable with an empty response queue.

## Capabilities

### Modified capabilities

- `board-decision-page` gains a compact phone tab strip and puts deferred-item navigation in the phone overflow sheet.

## Impact

The standalone web page and its browser tests change. This presentation is specific to the web client and uses the existing daemon contract shared with the TUI and native macOS app.
