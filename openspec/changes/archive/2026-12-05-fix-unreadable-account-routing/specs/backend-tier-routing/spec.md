## MODIFIED Requirements

### Requirement: Headroom picks the least-used tier when every known tier is over threshold

Under the `headroom` strategy, candidate tiers SHALL rank in this order:

1. a tier with a known reading and headroom;
2. a tier with no reading whose account is not `unreadable`;
3. a tier with a known reading at or over its threshold;
4. a tier whose account is `unreadable`.

A tier whose account is `signed_out` SHALL NOT be selected; it is skipped with a log line naming the account and the reason. Within the third group, resolution SHALL select the lowest usage percent (ties by list order) and log "all tiers over threshold; least-used". Within the fourth group, it SHALL select by fewest recent spawns (ties by list order) and log that it chose an unreadable account. When every tier is skipped, resolution SHALL return empty so the existing default-backend precedence applies. Explicit backend and account pins still constrain the candidate set.

#### Scenario: Unknown beats over-threshold

- **WHEN** one tier is known and over threshold and another has no reading and healthy health
- **THEN** the unread tier is selected

#### Scenario: Known with headroom beats unknown

- **WHEN** one tier is known with headroom and another has no reading
- **THEN** the known tier is selected

#### Scenario: All tiers over threshold

- **WHEN** default Claude is at 98% and personal Claude at 93%, both threshold 90
- **THEN** the personal account is selected, not the default

#### Scenario: Over-threshold beats unreadable

- **WHEN** default Claude is known at 54% with threshold 50 and personal Claude has no reading and is `unreadable`
- **THEN** the default account is selected

#### Scenario: Signed-out account is never picked

- **WHEN** personal Claude is `signed_out` and every other tier is over threshold
- **THEN** the least-used over-threshold tier is selected and personal is not

#### Scenario: Only signed-out tiers remain

- **WHEN** every candidate tier's account is `signed_out`
- **THEN** resolution returns empty and the default-backend precedence applies

## ADDED Requirements

### Requirement: Signed-out accounts are excluded from every routing strategy

Under the `ordered` strategy, a tier whose account is `signed_out` SHALL be skipped. An `unreadable` account SHALL be treated as unknown, as before. Last-known reading recall SHALL NOT be used for a `signed_out` account. An `unreadable` account SHALL keep its recall under the existing 6-hour and reset-time limits.

#### Scenario: Ordered strategy skips signed out

- **WHEN** the first tier's account is `signed_out` and the second tier has room
- **THEN** the second tier is selected

#### Scenario: No recall for a signed-out account

- **WHEN** a `signed_out` account has a remembered reading of 10% from one hour ago
- **THEN** routing does not score that reading and excludes the account

### Requirement: Duplicate-identity accounts are excluded like signed-out accounts

A tier whose account has health `duplicate` SHALL be skipped under every strategy, exactly like `signed_out`. Its last-known reading SHALL NOT be recalled. The skip SHALL be logged, naming the account it duplicates.

#### Scenario: Duplicate account is skipped

- **WHEN** `personal` is `duplicate` of `default` and has a remembered reading of 10%
- **THEN** routing does not select `personal` and logs that it is the same Claude login as `default`
