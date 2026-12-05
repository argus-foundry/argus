## ADDED Requirements

### Requirement: Resident account choice treats signed-out accounts as unusable

When the resident picks or automatically switches accounts from `resident.accounts`, an account whose health is `signed_out` SHALL be treated exactly like a depleted account. It is skipped when picking, it triggers an automatic switch away when the resident is running on it, and it counts toward "every listed account is unusable". An `unreadable` account SHALL NOT be treated as depleted.

#### Scenario: Resident leaves a signed-out account

- **WHEN** the resident runs on `personal`, `personal` becomes `signed_out`, and `default` is listed and not depleted
- **THEN** the resident's automatic switch moves it to `default` under the existing confirmation ticks and cooldown

#### Scenario: Resident start skips a signed-out account

- **WHEN** `resident.accounts` is `["personal", "default"]` and `personal` is `signed_out`
- **THEN** the resident starts on `default`

### Requirement: Resident account choice treats duplicate-identity accounts as unusable

An account whose health is `duplicate` SHALL be treated by the resident's account choice exactly like a `signed_out` account. Running on it would spend another listed account's budget under the wrong name.

#### Scenario: Resident skips a duplicate account

- **WHEN** `resident.accounts` is `["personal", "default"]` and `personal` is `duplicate` of `default`
- **THEN** the resident starts on `default`
