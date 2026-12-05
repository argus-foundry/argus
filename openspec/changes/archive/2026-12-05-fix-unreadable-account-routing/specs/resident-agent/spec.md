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

### Requirement: A manual move onto a flagged account is re-checked before it is undone

When the human moves the resident by hand onto an account flagged `signed_out` or `duplicate`, the automatic switch SHALL NOT move it away on that flag alone. It SHALL first re-check that account once: re-run the identity check and probe the account, in the background, holding the switch until the re-check finishes. The switch then decides on the fresh health. A re-check runs at most once per manual move.

#### Scenario: The human fixed the account

- **WHEN** `work` is flagged `signed_out`, the human runs `/login` for it and moves the resident onto it by hand, and the re-check reads its usage
- **THEN** `work`'s health returns to `ok` and the resident stays on `work`

#### Scenario: The account is still signed out

- **WHEN** the human moves the resident by hand onto `work`, and the re-check still finds it signed out
- **THEN** the resident moves off `work` under the existing confirmation ticks, and the re-check is not repeated
