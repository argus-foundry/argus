## ADDED Requirements

### Requirement: An auto move skips signed-out and duplicate-login accounts

When a Claude task is moved with the `auto` target, the system SHALL exclude from the candidates every account whose health is `signed_out` or `duplicate`. Their unknown reading would otherwise score as 0% used and make them the preferred target. This SHALL hold on every surface: a move run in the TUI process reads account health from the daemon, where health lives, as it already does for usage; the picker's "auto (now X)" preview applies the same filter. An account named explicitly SHALL still be allowed: that is the user's call. When no candidate remains, the move SHALL be refused with the existing "no other account" error.

#### Scenario: Auto move avoids a signed-out account

- **WHEN** a Claude task on `personal` is moved with `auto`, `work` is signed out and `default` is healthy
- **THEN** the task moves to `default`

#### Scenario: Explicit target is allowed

- **WHEN** a Claude task on `personal` is moved explicitly to `work`, which is signed out
- **THEN** the move proceeds to `work`
