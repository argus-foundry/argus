## Why

Argus's 2.5 MiB Decide proxy cap rejects full-size screenshots that Takk v1.8.0 can preserve.

## What changes

- Pin embedded Takk to v1.8.0 and raise the Decide reply image upload cap to 26 MiB.
- Verify framed paste and receipt downloads with a screenshot larger than 2.5 MiB.

## Capabilities

### Modified capabilities

- `board-decision-page` updates the reply image proxy limit and documents original receipts.

## Impact

The change affects embedded Takk, the Argus Decide proxy, and browser tests. The web Projects frame and any client opening proxied Decide inherit the change through the existing routes. Native TUI and macOS board APIs have the same contract.
