## ADDED Requirements

### Requirement: Soonest reset ranks eligible tiers by weekly reset

Under `soonest_reset`, automatic tier selection SHALL compute each known tier's usage from its fullest valid measured window plus its unsettled spawn penalty. It SHALL exclude a known tier if that total is at or above `threshold_pct`, or if adding the next reservation would bring the total to at least 100%. Among eligible measured tiers with a valid future weekly reset it SHALL select the earliest reset instant, breaking exact ties by largest remaining room below the configured threshold, then by tier order. Measured tiers with room and no usable weekly reset SHALL follow, ordered by remaining room then tier order. Backend, account and coordinator capability constraints SHALL still apply. The new strategy SHALL use this behavior in each legacy ranking mode and in cache-only previews.

#### Scenario: Weekly reset wins even when five-hour usage is fuller

- **WHEN** personal is at 65% five-hour usage and 30% weekly usage, its weekly reset precedes work's, both tiers are below threshold, and work has more headroom
- **THEN** personal is selected using its weekly reset and 65% as its measured usage for the cutoff

#### Scenario: Cutoff diverts work

- **WHEN** personal would rank first by weekly reset but its five-hour usage or its usage plus unsettled reservations reaches its threshold
- **THEN** the next eligible tier wins

#### Scenario: The next reservation would exhaust quota

- **WHEN** the first tier has effective usage of 96% and threshold 100%
- **THEN** the 5-point estimate for the next reservation makes that tier ineligible

#### Scenario: Close and equal resets

- **WHEN** two eligible tiers have weekly resets a minute apart
- **THEN** the earlier one wins
- **AND** at the same instant, larger remaining room wins and configured tier order breaks a remaining tie

#### Scenario: A measured tier lacks a usable weekly reset

- **WHEN** one under-threshold tier has only a valid five-hour reading and a second under-threshold tier has a valid future weekly reset
- **THEN** the second wins
- **AND** the first remains a measured fallback if no eligible dated tier remains

#### Scenario: A burst crosses the cutoff before the next probe

- **WHEN** the earliest-reset tier is measured at 72% with threshold 80%, without a new observation or existing reservations
- **THEN** the first two automatic launches may choose it
- **AND** a third launch sees 82% estimated usage and chooses the next eligible tier

### Requirement: Soonest reset reports quota-blocked automatic launches

Under `soonest_reset`, if no eligible measured tier remains, Argus SHALL choose among unknown-usage tiers without an unhealthy flag by fewest recent spawns, then tier order. Named Codex accounts and `none`-probe tiers SHALL be treated as unknown. Unreadable accounts without usable recalled usage SHALL only be selected as a last resort when no otherwise eligible tier was blocked by quota, with the same spawn-count tie-break. After the existing permitted backend search, if at least one otherwise eligible tier was quota-blocked and none qualifies, Argus SHALL report that no automatic route has quota available. This outcome SHALL neither fall through to a concrete default nor persist a task, worktree, session or reservation. With no applicable tier or quota block, the existing default and account precedence SHALL apply. The strategy SHALL neither move nor stop existing sessions.

#### Scenario: Unknown fallback when measured tiers are blocked

- **WHEN** all measured tiers are at or above cutoff and a healthy named Codex or `none`-probe tier is compatible
- **THEN** Argus selects the compatible unknown-usage tier with the fewest recent spawns, breaking ties by tier order

#### Scenario: A failed probe does not erase a known limit

- **WHEN** an unreadable account's last usable recalled reading is above cutoff and no other automatic route qualifies
- **THEN** Argus reports the quota block instead of selecting that account as unknown

#### Scenario: Every permitted tier is quota-blocked

- **WHEN** every tier allowed by request constraints and existing backend precedence is known to have reached its cutoff
- **THEN** preview reports no automatic route
- **AND** creation fails with the same reason before creating any task, worktree, session or reservation
