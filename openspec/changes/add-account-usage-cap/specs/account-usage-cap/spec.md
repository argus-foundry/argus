## ADDED Requirements

### Requirement: Per-account usage caps are configured, default none

The system SHALL read an `[account_usage_caps]` config table mapping account names (including the reserved `default`) to a whole-number maximum usage percent from 1 to 100. An account with no entry SHALL have no cap. An entry outside 1–100 SHALL be ignored (no cap) and SHALL log one warning naming the account and value.

#### Scenario: No entry means no cap

- **WHEN** `[account_usage_caps]` has no entry for `personal`
- **THEN** new work on `personal` is never refused or rerouted for usage reasons

#### Scenario: Out-of-range value is ignored with a warning

- **WHEN** `[account_usage_caps]` sets `personal = 150`
- **THEN** `personal` has no cap and a warning naming `personal` and `150` is logged

### Requirement: An account is capped when its routing usage reaches its cap

An account with a cap SHALL be considered capped when its routing usage (the fuller valid five-hour or weekly window, including recent-spawn placeholders) is at or above the cap. An account whose reading is unknown SHALL NOT be considered capped, and the system SHALL log that the cap was not enforced for lack of a reading.

#### Scenario: Usage at the cap

- **WHEN** `personal` has a cap of 90 and its weekly window reads 90%
- **THEN** `personal` is capped

#### Scenario: Unknown reading fails open

- **WHEN** `personal` has a cap of 90 and no valid or last-known reading exists
- **THEN** `personal` is not capped and the missing reading is logged

### Requirement: Automatic routing skips capped accounts

Tier routing under both the `ordered` and `headroom` strategies, including the least-used fallback and the any-backend step, SHALL exclude tiers whose account is capped whenever at least one candidate tier's account is not capped. `auto` account-move target selection SHALL likewise skip capped accounts while an uncapped account exists.

#### Scenario: Capped account's tier is skipped

- **WHEN** an unpinned task is routed, `personal` is capped, and the `default` tier is over its threshold but uncapped
- **THEN** the task is routed to `default`

#### Scenario: Auto move skips a capped account

- **WHEN** a task is moved with target `auto` and the least-used account is capped while another account is not
- **THEN** the uncapped account is chosen

### Requirement: New work on a capped account asks to move or proceed

When creating a new task (every creation path, through the shared creation primitive), the system SHALL check the final resolved account after backend and account resolution and before creating any worktree, task row, or spawn reservation. If that account is capped and the request does not say to proceed over the cap, creation SHALL be refused with an over-cap result carrying the account, its usage percent, its cap, the binding window, and a suggested account (the least-used uncapped account the backend supports, or none). The check SHALL apply regardless of how the account was chosen: explicit, project mapping, inherited pin, or routing. A request that says to proceed SHALL create the task on the capped account. Choosing to move SHALL retry with the suggested account and store the task as routable.

#### Scenario: Pinned work is refused before side effects

- **WHEN** a task for a project mapped to `personal` is created while `personal` is capped
- **THEN** creation is refused with the account, usage, cap, window, and suggested account, and no worktree or task row exists

#### Scenario: Proceed creates on the capped account

- **WHEN** the same request is repeated with proceed-over-cap
- **THEN** the task is created and started on `personal`

#### Scenario: Move uses the suggestion and stays routable

- **WHEN** the human chooses to move and the suggestion is `default`
- **THEN** the task is created on `default` and stored as routable, so its children route rather than inherit

#### Scenario: Inherited pin is checked

- **WHEN** a coordinator pinned to `personal` spawns a worker while `personal` is capped
- **THEN** the spawn is refused with the over-cap result

### Requirement: Existing tasks are not checked

Resuming, restarting, recycling, or explicitly moving an existing task to an account SHALL NOT be refused or rerouted for usage caps, and running sessions SHALL NOT be stopped or moved when their account becomes capped.

#### Scenario: Restart on a capped account proceeds

- **WHEN** an existing task on `personal` is restarted while `personal` is capped
- **THEN** it restarts on `personal` without any prompt

### Requirement: Interactive surfaces offer move, proceed, or cancel

The TUI (new-task form, Hera new coordinator, TUI-initiated spawn), the web new-task form, and the macOS new-task sheet SHALL respond to an over-cap result with a prompt stating the account, usage, cap, and window. The prompt SHALL offer moving to the suggested account (omitted when there is none), proceeding on the capped account, and cancelling, and SHALL retry creation accordingly.

#### Scenario: TUI prompt retries with the chosen option

- **WHEN** a TUI new task is refused over cap with suggestion `default` and the human picks "Proceed on Personal"
- **THEN** creation is retried with proceed-over-cap and the task starts on `personal`

#### Scenario: No suggestion hides the move option

- **WHEN** every other account the backend supports is also capped
- **THEN** the prompt offers only proceed and cancel

### Requirement: REST and MCP report over-cap and accept an override

`POST /api/tasks` SHALL respond `409` with JSON `{"error":"account_over_cap","account","usage_pct","cap_pct","window","suggested"}` on an over-cap result, and SHALL accept `"over_cap":"proceed"`. The MCP `task_create`, `hera_spawn_worker`, and `hera_new_orchestrator` tools SHALL accept an `over_cap` parameter whose value `proceed` overrides the cap. On an over-cap result they SHALL return error text naming the account, usage, cap, and window, giving the exact retry for moving (`account="<suggested>"`) and for proceeding (`over_cap="proceed"`), and instructing the agent to ask the human rather than choose.

#### Scenario: REST 409

- **WHEN** a REST create is refused over cap
- **THEN** the response is 409 with `error` `account_over_cap` and the cap details

#### Scenario: MCP instructs the agent to ask

- **WHEN** `hera_spawn_worker` is refused over cap
- **THEN** the tool error names both retries and says to ask the human before retrying

### Requirement: Scheduled runs on a capped account are skipped with a notification

A scheduled run whose new task would land on a capped account SHALL NOT start. The system SHALL log the skip and send a push notification naming the schedule and the account.

#### Scenario: Schedule skipped

- **WHEN** a schedule fires while its task's account is capped
- **THEN** no task starts and a push notification names the schedule and the capped account
