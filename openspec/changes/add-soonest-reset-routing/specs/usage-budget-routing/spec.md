## ADDED Requirements

### Requirement: Weekly reset is independently available to tier ranking

For reset-aware tier ranking, Argus SHALL preserve window identity, measured percentage, measurement time and reset for each available account window in the existing routing snapshots and bounded last-known path. It SHALL expose a weekly reset only from an independently valid seven-day window for the candidate's own account, regardless of which window is fuller. Expiry at or before selection time SHALL invalidate that window without discarding another still-valid window, refreshing measurement age or inferring that quota is zero. Decoding an older snapshot or an unlabeled reading SHALL NOT substitute an unidentified reset for a weekly reset. For default Codex, Argus SHALL use the 10,080-minute rollout window for weekly order and SHALL honor the 300-minute rollout window for eligibility when present. A held depleted reading SHALL still count as 100% even without a reset.

#### Scenario: Weekly reset survives a fuller window and a cache miss

- **WHEN** a remembered account snapshot within the recall bound has a fuller five-hour window and a separately identified still-valid weekly window
- **THEN** a probe miss leaves the weekly reset available for ordering without changing the limiting percentage or measurement age

#### Scenario: Cached weekly reset passes before selection

- **WHEN** the weekly window expires at decision time while a five-hour window is still valid
- **THEN** routing uses the five-hour percentage and treats the weekly reset as unknown
- **AND** if no valid window remains, routing treats usage as unknown

#### Scenario: A Codex rollout carries both windows

- **WHEN** a default Codex rollout includes a 300-minute window over threshold and a 10,080-minute window under threshold
- **THEN** reset-aware routing sees the weekly reset and skips the tier because of the valid five-hour limit
- **AND** slot order does not affect the outcome

#### Scenario: Codex fallback exposes an unlabeled reset

- **WHEN** Codex PTY output has a usable usage figure and no reset attributable to its weekly window
- **THEN** the figure can inform eligibility but the time does not rank the tier's weekly reset
