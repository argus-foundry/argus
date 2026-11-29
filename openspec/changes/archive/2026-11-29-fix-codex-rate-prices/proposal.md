## Why

The Codex rates in the embedded `rates.toml` came from aggregator listings and were wrong in three ways once checked against OpenAI's official pricing page (Standard speed, checked 2026-11-29):

- `gpt-6.2-sol` had no long-context tier, so calls over the threshold were underpriced.
- `gpt-6-astra` had no entry at all, so Codex runs on it accrued no cost.
- Every Codex entry stored the 30-minute cache-write price in `cache_write_1h`, where the 12-hour price belongs.

## What Changes

- Add a long-context tier to `gpt-6.2-sol`.
- Add a `gpt-6-astra` entry with base and long-context rates.
- Set `cache_write_1h` to OpenAI's 12-hour cache-write price on every Codex entry. `cache_write_5m` keeps the 30-minute price, which is the one the Codex sweeper charges.
- Cite OpenAI's official pricing page on all four Codex entries and drop the "unverified" caveats. The long-context threshold (272,000 input tokens) is not stated on the page and stays an assumed value.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cost-estimation`: the embedded default rate table also seeds `gpt-6-astra`, and every seeded Codex model carries a long-context tier.

## Impact

- **Code:** `internal/pricing/rates.toml` and `internal/pricing/load_test.go` only. No pricer or sweeper logic changes.
- **Existing installs:** an already-installed `~/.argus/rates.toml` is never overwritten, so these figures have to be copied there by hand.
- **Frontend parity:** costs are daemon-computed and read by the TUI, web, and macOS clients alike; no wire-contract or client change.
