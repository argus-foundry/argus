## Why

People can paste screenshots into Decide replies, but Argus forwards only the reply text to agents today.

## What Changes

- Persist Takk reply attachment references with Hera board notices.
- Deliver images with message bodies in Hera MCP and identify them in text for clients that cannot render images.
- Show an attachment marker in doorbells and message history.

## Capabilities

### New Capabilities

### Modified Capabilities

- `hera-messaging`: Deliver Decide reply images alongside authorized Hera messages.

## Impact

Takk client, Argus notice bridge, SQLite, Hera MCP, and Hera message history.
