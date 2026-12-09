# backend-tier-routing Specification

## Purpose

Drives default task-backend resolution via an ordered, user-configurable `[backend_routing]` tier list, probing real usage headroom per backend so a task with no explicit or project-level backend can automatically balance across e.g. Claude and Codex instead of always landing on one default. Consulted uniformly by every task-creation path (`agent-execution`'s shared precedence), including hera worker/freelance spawn, with hera coordinator/sub-coordinator spawn as the one deliberate, structurally-enforced exception (`hera-coordination`).
## Requirements
### Requirement: Ordered tier list drives default backend resolution

The system SHALL support an ordered list of backend tiers, each naming a backend that must exist in the configured backend roster and a probe kind (`claude_usage`, `codex_usage`, or `none`). The resolver SHALL walk the list in order and return the first tier that is available: an uncapped (`none`) tier is always available; a capped tier is available when its probe's cached usage percentage is below its configured threshold, or when the cached reading is stale or unknown (fail open). If no tier list is configured, or every capped tier is over threshold and no uncapped tier exists in the list, the resolver SHALL return empty, deferring to the existing single default-backend precedence.

#### Scenario: First tier under threshold is selected

- **WHEN** the tier list has a capped first tier below its threshold
- **THEN** the resolver returns that tier's backend without consulting later tiers

#### Scenario: First tier over threshold falls through to the next

- **WHEN** the first tier is capped and at or above its threshold, and a second tier is below its threshold (or uncapped)
- **THEN** the resolver returns the second tier's backend

#### Scenario: All capped tiers exhausted falls through to an uncapped tier

- **WHEN** every capped tier in the list is at or above its threshold and the list contains a `none`-probe tier
- **THEN** the resolver returns the uncapped tier's backend

#### Scenario: No tier list configured

- **WHEN** no tiers are configured
- **THEN** the resolver returns empty and the caller falls back to the existing single default-backend precedence

#### Scenario: Stale or unknown usage reading is treated as available

- **WHEN** a capped tier's usage probe has no cached reading yet, or the cached reading is older than the probe's staleness window
- **THEN** that tier is treated as available (not over threshold) rather than blocking resolution

### Requirement: Probe kinds are dispatched by kind string, independent of backend name

The system SHALL resolve a tier's usage percentage by dispatching on the tier's `probe` field (`claude_usage`, `codex_usage`, `none`), independent of which backend name the tier carries. Each kind's probe implementation MAY be hardcoded, provider-specific code — no generic prober interface or runtime plugin registration is required. Adding a new probe kind SHALL be a small, contained addition (a new dispatch case plus a new hardcoded probe implementation), not a change to the tier-list resolution loop itself.

#### Scenario: Unknown probe kind is treated as uncapped-unavailable, not an error

- **WHEN** a tier names a probe kind with no matching dispatch case
- **THEN** the tier is skipped (treated as never available) and resolution continues to the next tier, without erroring the caller

### Requirement: Claude usage probe (existing behavior, reused)

The system SHALL determine Claude usage via the existing headless `/usage` PTY probe and in-memory cache, fail-open on any probe or parse error exactly as today's hera-scoped probe behaves, and cache percentage + reset timestamp for synchronous, non-blocking reads by the tier resolver.

#### Scenario: Cache read never blocks resolution

- **WHEN** the tier resolver reads the Claude probe's cached usage percentage
- **THEN** it never triggers a live probe synchronously

### Requirement: Codex usage probe prefers a free local-file read, falls back to a costed live probe

The system SHALL determine Codex usage primarily by reading the `rate_limits.used_percent` field from the most recent Codex CLI rollout log file (`~/.codex/sessions/**/rollout-*.jsonl`), without spawning any subprocess, when a rollout file newer than the probe's staleness window exists. When no sufficiently fresh rollout file exists, the system SHALL fall back to a headless `codex` PTY probe that sends a minimal message and reads the rendered `/status` output, on the same background cadence as the Claude probe, ONLY when that fallback has been explicitly opted into (see "Costed Codex PTY fallback is opt-in and disabled by default" below). When the fallback is not opted into, a stale-or-missing rollout read SHALL leave the cached reading stale/unknown, exactly like any other fail-open probe miss, rather than spending Codex quota. Both paths SHALL fail open: any read, parse, or subprocess error leaves the previous cached value in place (or unknown, if none exists) and logs via uxlog without erroring the caller.

#### Scenario: Fresh rollout file satisfies the probe with no subprocess

- **WHEN** a Codex rollout log newer than the staleness window contains a `rate_limits` record
- **THEN** the probe reads `used_percent` from that file and does not spawn a `codex` subprocess

#### Scenario: No fresh rollout file falls back to the live PTY probe when opted in

- **WHEN** no Codex rollout log newer than the staleness window exists AND the costed PTY fallback is opted into
- **THEN** the probe spawns a headless `codex` session, sends a minimal message, and parses the rendered `/status` output

#### Scenario: No fresh rollout file leaves the cache stale when the fallback is not opted into

- **WHEN** no Codex rollout log newer than the staleness window exists AND the costed PTY fallback has NOT been opted into (the default)
- **THEN** the probe does not spawn a `codex` subprocess, the cache is left exactly as it was (stale or unknown), and the skip is logged via uxlog

#### Scenario: Rollout file exists but has no rate_limits record

- **WHEN** the most recent rollout file has no `rate_limits` field in any record
- **THEN** the probe treats this the same as no fresh file (falling back to the PTY probe, or leaving the cache stale, per the opt-in state above)

#### Scenario: Live probe fails

- **WHEN** the fallback `codex` PTY probe's subprocess errors, times out, or its output does not parse
- **THEN** the cache is left unchanged (or unknown) and the failure is logged, with no error propagated to any caller

### Requirement: Tier list configuration source precedence

The system SHALL read the tier list from `config.toml`'s `[backend_routing]` table when at least one `[[backend_routing.tier]]` entry is present, treating that list as authoritative in full. When `config.toml` defines no tier list, the system SHALL read a tier list persisted via the Settings UI (a structured DB-backed store) instead. The two sources SHALL NOT be merged.

#### Scenario: config.toml tier list is authoritative

- **WHEN** `config.toml` defines one or more tiers under `[backend_routing]`
- **THEN** the resolver uses exactly that list, ignoring any DB-persisted tier list

#### Scenario: DB tier list used when config.toml defines none

- **WHEN** `config.toml` has no `[backend_routing]` table or an empty tier list
- **THEN** the resolver uses the tier list persisted via the Settings UI, if any

### Requirement: A misconfigured tier is skipped, never fatal

The system SHALL skip, rather than error on, a tier whose backend name is not present in the configured backend roster, treating it as never available. A tier list containing only misconfigured tiers SHALL behave identically to no tier list being configured.

#### Scenario: Tier names a nonexistent backend

- **WHEN** a tier's backend name is not present in `cfg.Backends`
- **THEN** that tier is skipped during resolution and never returned

#### Scenario: Every tier misconfigured degrades to default precedence

- **WHEN** every configured tier names a nonexistent backend
- **THEN** the resolver returns empty and the caller falls back to the existing single default-backend precedence

### Requirement: Costed Codex PTY fallback is opt-in and disabled by default

The system SHALL control whether the costed Codex PTY `/status` fallback (above) may ever run via a config.toml-only setting (`[backend_routing].codex_pty_fallback_enabled`), defaulting to `false` when absent. The system SHALL read this setting live on every probe tick, so a config.toml edit takes effect without a daemon restart. This setting SHALL NOT have a DB/Settings-UI surface, matching the config.toml-only v1 scoping the retired `[hera.worker_budget]` switch previously used.

#### Scenario: Absent setting defaults to disabled

- **WHEN** `[backend_routing]` has no `codex_pty_fallback_enabled` key
- **THEN** the costed PTY fallback never runs, regardless of rollout-file staleness

#### Scenario: Enabling takes effect without a restart

- **WHEN** an operator sets `codex_pty_fallback_enabled = true` in `config.toml` while the daemon is already running
- **THEN** the very next probe tick honors it, with no daemon restart required

#### Scenario: Disabling takes effect without a restart

- **WHEN** an operator removes or sets `codex_pty_fallback_enabled = false` while the daemon is already running
- **THEN** the very next probe tick stops spawning the costed fallback

### Requirement: Hera coordinator and sub-coordinator spawn are excluded from tier-list routing

Coordinator and sub-coordinator routing SHALL restrict automatic selection to Claude-capable backend tiers, including their accounts. Non-Claude tiers SHALL never determine an automatic coordinator backend. If no eligible tier is available, the system SHALL preserve the existing Claude-capable project/default resolution and literal claude fallback. Explicit backend overrides SHALL remain honored with the existing warning for non-Claude choices.

#### Scenario: Idle personal Claude account protects coordinator quota

- **WHEN** headroom routing sees an exhausted work Claude tier, an available personal Claude tier, and a Codex tier
- **THEN** an unpinned coordinator uses personal Claude, regardless of Codex headroom

### Requirement: Tiers select a backend and account together

Each tier SHALL support an optional account in config.toml and backend_tiers storage. The resolver SHALL return backend and account together, using the tier's account for its usage measurement unless an explicit or project account overrides it. Omitted tier accounts SHALL retain existing default-account resolution. Ordered/headroom strategies, threshold semantics, tie order, unknown-reading behavior, and exhausted-tier fallback SHALL remain unchanged. A tier account failing ValidateAccount or AccountSupports SHALL be skipped with a warning emitted through both uxlog and slog; routing SHALL never borrow a different account's Claude usage.

#### Scenario: Personal tier has more headroom

- **WHEN** headroom routing sees work Claude at 96% and personal Claude at 0%, both with threshold 90
- **THEN** it returns the personal Claude backend/account pair

#### Scenario: Invalid account is skipped

- **WHEN** a tier names an unknown, invalid, or backend-incompatible account
- **THEN** it is skipped with both warnings, and remaining tiers are considered

#### Scenario: Named account has no measurements

- **WHEN** personal has no fresh bridge usage
- **THEN** it is unknown under the existing fail-open strategy and never scored using work's reading

#### Scenario: Explicit backend still permits account selection

- **WHEN** the caller pins a backend but supplies no account and the project has no account pin
- **THEN** routing selects among that backend's valid tiers using the configured strategy and returns its account without changing the backend

#### Scenario: Named Codex identity lacks an account-scoped probe

- **WHEN** a Codex tier selects a named account
- **THEN** its reading is unknown rather than borrowed from the default account; account-scoped Codex rollout reading remains the named follow-up named-codex-usage-probes

### Requirement: Tier resolution in the TUI process uses the daemon's usage readings

Usage probe caches are populated only in the daemon. When the TUI is connected to the daemon, every tier resolution performed in the TUI process SHALL use Claude usage per account (including default) and the Codex reading taken from the daemon, and SHALL NOT perform a daemon call on the resolving goroutine: readings come from a cached snapshot that is refreshed in the background, refreshed at most once a minute, so a snapshot may be up to five minutes stale. When no snapshot exists yet, the snapshot is older than five minutes, or the daemon read fails, resolution SHALL fall back to the process's local caches and a refresh failure SHALL be logged. Remote (`--remote`) task creation is unaffected because it resolves in the daemon over REST.

#### Scenario: TUI routes on the daemon's readings

- **WHEN** the daemon reports default Claude at 98% and personal Claude at 70% (both threshold 90) and the TUI process's local caches are empty
- **THEN** a TUI-initiated creation resolves to the personal account

#### Scenario: Daemon read fails

- **WHEN** the background daemon usage refresh returns an error and no fresh snapshot exists
- **THEN** resolution uses local caches, and a log line records the refresh failure

#### Scenario: Slow daemon never blocks resolution

- **WHEN** the daemon usage call blocks indefinitely
- **THEN** resolution returns immediately using the last snapshot, or local caches if none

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

### Requirement: Unpinned account requests are routed and persisted as routable

A task created without an explicit or project account (a blank account, which the new-task forms submit when `default` is selected) SHALL have its account chosen by tier routing. The task SHALL be persisted with `account_routed=true`, storing the routed account name, or a blank account when routing lands on `default`. An explicit account (a configured name or `default`) SHALL remain a pin that scores every Claude tier as that account. Every account decision SHALL be logged with a `[routing]` prefix stating whether it was auto-routed or pinned.

#### Scenario: Unpinned request routes by headroom

- **WHEN** a task is created with a blank account, `default` is at 70% and `personal` at 7% (both threshold 80)
- **THEN** the task runs on `personal` and is stored `account_routed=true`

#### Scenario: Implicit default is still routable

- **WHEN** routing lands on `default` for a blank-account task
- **THEN** the stored account is blank and `account_routed` is true

#### Scenario: Explicit default stays a pin

- **WHEN** a task is created with account `default`
- **THEN** it is stored as `default`, `account_routed` is false, and routing does not move it

### Requirement: Children of an unpinned parent route; children of a pinned parent inherit

Hera workers (via the orchestrator's coordinator task), MCP `task_create` callers and forks SHALL treat a parent whose stored account is blank or `account_routed` as unpinned, so the child routes. A parent with a non-blank, non-routed account SHALL pass that account as an inherited pin. No path SHALL convert a blank parent account into a `default` pin.

#### Scenario: Worker of an auto-routed coordinator routes

- **WHEN** a coordinator stored blank + routed spawns a worker
- **THEN** the worker is routed by headroom, not pinned to `default`

#### Scenario: Worker of a pinned coordinator inherits

- **WHEN** the coordinator is pinned to `personal`
- **THEN** the worker runs on `personal`

#### Scenario: Fork of a routed task routes

- **WHEN** a task stored blank + routed is forked
- **THEN** the fork's account is chosen by routing

### Requirement: Recent spawns penalize an account during routing

Routing SHALL always score each tier's real usage reading, and SHALL add a recent-spawn penalty of 5 usage points per spawn on the same backend and account as a short-lived placeholder for usage the next reading has not yet measured. A spawn SHALL stop counting only once a reading for that account taken at least 5 minutes after the spawn is available (a fresher reading taken sooner cannot yet reflect the spawn's usage), and SHALL never count after 30 minutes (the backstop for readings without a timestamp). The penalty applies to threshold checks and headroom scoring. A spawn SHALL be recorded atomically with the resolution that produced it so concurrent spawns observe each other. Among tiers with no usable reading, the tier with the fewest recent spawns SHALL win, list order breaking ties. The penalty SHALL be deterministic given an injectable clock and SHALL be logged with a `[routing]` prefix whenever it is applied.

#### Scenario: Burst alternates between accounts

- **WHEN** headroom routing sees `default` at 40% and `personal` at 38% (threshold 80) and four spawns resolve in a row
- **THEN** the spawns do not all land on `personal`; the penalty moves later spawns to `default`

#### Scenario: Fresh reading clears the penalty

- **WHEN** a reading taken at least 5 minutes after the last spawn arrives for the account
- **THEN** that spawn adds no penalty and the real reading is scored alone

#### Scenario: Early reading does not clear the penalty

- **WHEN** a reading arrives 2 seconds after a spawn
- **THEN** the spawn still adds its penalty

#### Scenario: Penalty expires

- **WHEN** the last spawn on an account is older than 30 minutes
- **THEN** it adds no penalty

#### Scenario: Pure resolution does not reserve

- **WHEN** a caller resolves a backend without creating a task
- **THEN** no spawn is recorded

### Requirement: Unpinned account resolution order

When no account is pinned, the account SHALL be resolved in this order, first match wins: (1) the project's `project_accounts` account, if valid; (2) the best account by routing strategy among the tiers of the task's backend (the explicit backend, else the project's backend, else the best tier overall); (3) when the backend was not given explicitly and the project's backend has no eligible tier, the best tier overall across ANY backend, adopting that tier's backend and account together. An explicitly requested backend SHALL never be changed by step 3. Hera coordinator and sub-coordinator spawns always carry an explicit Claude-capable backend, so they SHALL never reach step 3 and always stay on Claude. When no step yields an account the task runs on the default account (stored blank). The deciding step SHALL be logged with a `[routing]` prefix.

#### Scenario: Project account wins

- **WHEN** `project_accounts` maps the project to `work` and `personal` has more headroom
- **THEN** the task runs on `work`

#### Scenario: Backend's best account

- **WHEN** the project has no account pin, its backend is Claude, and `personal` has more Claude headroom than `default`
- **THEN** the task runs on `personal`

#### Scenario: Project backend has no tier, best overall on any backend

- **WHEN** the project's configured backend has no eligible tier and a Codex tier has the most headroom overall
- **THEN** the task adopts that tier's backend and account

#### Scenario: Explicit backend is never changed

- **WHEN** the caller names a backend that has no eligible tier
- **THEN** step 3 is skipped and the backend is unchanged

#### Scenario: Coordinators stay on Claude

- **WHEN** a coordinator spawns while a Codex tier has the most headroom overall
- **THEN** the coordinator uses a Claude-capable backend

### Requirement: Spawns route on fresh readings, never unknown-to-first-tier

Usage readings SHALL be polled every 5 minutes. Before resolving a spawn's backend/account with a tier list configured, task creation SHALL force a fresh usage read (debounced to one probe round per 30 seconds, fail-open to cached readings on error); the spawn SHALL wait at most 5 seconds for it, even when a probe is queued behind an in-flight poll probe, and a round abandoned at the cap SHALL still count for the debounce; a TUI process SHALL obtain it through a daemon RPC and re-dial the daemon once if its connection is dead. When a tier's reading is unavailable, routing SHALL score its last known reading if it was last available to routing at most 6 hours ago, instead of treating it as unknown, and SHALL log that it did; each of that reading's quota windows is remembered with its own reset, and the recall scores the fullest window that has not reset yet. Only a tier never read, last available more than 6 hours ago, or whose remembered windows have all since reset is unknown, and unknown tiers SHALL rotate by fewest recent spawns rather than resolving to the first tier in list order every time.

#### Scenario: Spawn probes first

- **WHEN** a task is created with tiers configured
- **THEN** a fresh usage read runs before the account is resolved, and a burst of spawns within 30 seconds shares one probe round

#### Scenario: Probe failure keeps the last known reading

- **WHEN** `default` was last read at 78% and `personal` at 8%, and both probes now fail
- **THEN** the spawn routes to `personal`

#### Scenario: A reset invalidates the last known reading

- **WHEN** Codex was last read at 100% with a reset an hour later, and no Codex reading is available after that reset
- **THEN** Codex is scored as unknown, not as 100%

#### Scenario: A refilled window stops counting

- **WHEN** an account was last read with its 5-hour window at 95% and its weekly window at 85%, and its 5-hour window has since reset
- **THEN** it is scored at 85%, until the weekly window resets too

#### Scenario: Fresh read is capped

- **WHEN** the fresh read's probe is still blocked after 5 seconds
- **THEN** the spawn stops waiting and routes on the cached or last known readings

#### Scenario: Dead TUI connection

- **WHEN** the TUI's daemon connection was lost to a daemon restart
- **THEN** routing re-dials once and uses the daemon's readings instead of treating every tier as unknown

### Requirement: Auto account moves leave the task routable

Moving a task's account with the `auto` target SHALL store the picked account with `account_routed=true`, so workers and children of the task route rather than inherit the pick. A move to a named account or explicit `default` SHALL store `account_routed=false` (a pin). This applies to every move entry point (REST, MCP, TUI) because they share one implementation.

#### Scenario: Auto move stays routable

- **WHEN** a task is moved with target `auto` and the picker chooses `work`
- **THEN** the task is stored on `work` with `account_routed=true`

#### Scenario: Named move pins

- **WHEN** a task is moved to `work` or to `default` by name
- **THEN** the task is stored with `account_routed=false`

### Requirement: Burst reservations track the spawn that made them

A burst reservation SHALL be rolled back when the spawn fails after reserving (including account validation, worktree, persistence and session-start failures), except when the session start is ambiguous and may still complete. When the task runs on a different account than the routed choice (for example the routed account cannot run the backend and the task falls back to `default`), the reservation SHALL be charged to the account the task actually runs on. Rollbacks and moves SHALL be logged with a `[routing]` prefix.

#### Scenario: Failed start releases the reservation

- **WHEN** a routed spawn reserves `work` and the session start fails
- **THEN** the ledger holds no reservation for `work`

#### Scenario: Fallback charges the real account

- **WHEN** routing picks an account that cannot run the backend and the task falls back to `default`
- **THEN** the reservation is charged to `default`, not to the picked account

### Requirement: Dynamic backend selection resolves through usage tiers

The system SHALL recognize the reserved backend name `dynamic` in default, project, and explicit task backend selection as a request to choose a concrete backend using the configured backend-routing tiers. It SHALL apply the existing tier strategy, probe freshness, threshold, account, and headroom semantics. The selected task SHALL persist the concrete backend name, not `dynamic`, and subsequent launches SHALL use that backend without re-routing it.

#### Scenario: Dynamic default selects first eligible tier

- **WHEN** the configured default backend is `dynamic` and a tier is eligible
- **THEN** task creation selects that tier's concrete backend and account

#### Scenario: Explicit dynamic selection uses configured tiers

- **WHEN** a task explicitly selects `dynamic` and at least one tier is eligible
- **THEN** task creation selects and persists the eligible tier's concrete backend

#### Scenario: Dynamic project selection uses configured tiers

- **WHEN** a project's backend is `dynamic` and at least one tier is eligible
- **THEN** task creation selects and persists the eligible tier's concrete backend

#### Scenario: No eligible tier falls back to the configured concrete default

- **WHEN** `dynamic` is selected and tier resolution returns no backend
- **THEN** task creation uses the configured default backend if it names an available concrete backend

#### Scenario: No tier or concrete fallback exists

- **WHEN** `dynamic` is selected, no tier resolves, and no available concrete default exists
- **THEN** task creation fails with the existing no-backend-configured error

#### Scenario: Pinned account skips incompatible tiers

- **WHEN** a task selects `dynamic`, pins a named account, and earlier tiers use backends that account cannot run
- **THEN** routing skips those tiers and selects the first eligible compatible tier, if one exists

#### Scenario: Pinned account rejects an incompatible fallback

- **WHEN** no dynamic tier resolves for a pinned account and the concrete default backend is unsupported by that account
- **THEN** routing fails with the existing no-backend-configured error instead of pairing the account with an incompatible backend

#### Scenario: Dynamic coordinator selection stays Claude-capable

- **WHEN** a Hera coordinator selects `dynamic` and configured tiers include Claude-capable and non-Claude backends
- **THEN** coordinator routing considers only Claude-capable tiers

#### Scenario: Dynamic coordinator selection scores all Claude tiers

- **WHEN** a Hera coordinator explicitly selects `dynamic` and its project has a concrete Claude backend
- **THEN** coordinator routing considers all eligible Claude-capable tiers instead of restricting selection to the project backend

#### Scenario: Dynamic coordinator fallback does not bypass tier selection

- **WHEN** a Hera coordinator explicitly selects `dynamic` and no tier resolves
- **THEN** coordinator routing uses only a configured compatible global concrete default, never the project backend or an implicit Claude fallback

#### Scenario: Inherited dynamic coordinator selection does not use implicit fallback

- **WHEN** a coordinator inherits `dynamic` from its project or global default and no Claude-capable tier or compatible concrete default resolves
- **THEN** coordinator routing fails instead of selecting the implicit Claude fallback

#### Scenario: Dynamic tier matches the effective default account

- **WHEN** dynamic routing has no explicit or project account pin and a tier uses the configured project or global default account
- **THEN** routing skips tiers whose backend the effective account cannot run

#### Scenario: Dynamic fallback matches the effective default account

- **WHEN** no dynamic tier resolves and the concrete default backend is unsupported by the effective project or global account
- **THEN** routing fails with the existing no-backend-configured error

#### Scenario: Real backend pins remain pinned

- **WHEN** a task or project selects a concrete backend other than `dynamic`
- **THEN** usage routing SHALL NOT replace that backend

### Requirement: Dynamic backend is available from backend selectors

The system SHALL expose `dynamic` as a reserved backend option in the shared backend listing and in local TUI selectors, with a human-readable `Dynamic` label. Backend administration SHALL NOT allow creating, updating, or deleting a configured command under the reserved `dynamic` name.

#### Scenario: Clients load backend choices

- **WHEN** an authenticated client requests the backend list
- **THEN** the response includes the reserved `dynamic` option alongside configured concrete backends

#### Scenario: Reserved selector cannot become a command backend

- **WHEN** an administrator attempts to create, update, or delete a configured backend named `dynamic`
- **THEN** the operation is rejected and no configured backend is changed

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
### Requirement: Quota-aware model defaults inside a backend

An opt-in launch policy SHALL select concrete targets consisting of a backend, exact provider/model where applicable, and a credential binding. Quota gates SHALL use the bound quota identity and the requested windows independently. Policies SHALL distinguish missing, stale and expired observations from measured zero. Explicit backend/model/account constraints and coordinator capability gates SHALL not be bypassed; valid diligence model selections SHALL take precedence over usage-aware model defaults.

#### Scenario: Both Claude windows have headroom

- **WHEN** a fresh unpinned Pi session matches an ordered policy preferring Sonnet and both bound Claude windows are known and strictly below 80%
- **THEN** Argus SHALL launch Pi with the configured Anthropic Sonnet target

#### Scenario: A Claude window is capped or unverified

- **WHEN** either required window is at or above 80%, stale, expired, missing or not attributable to the credential binding
- **THEN** Argus SHALL skip Sonnet and use the first eligible configured fallback
- **AND** if no fallback is eligible, Argus SHALL report no eligible route instead of silently selecting another credential or Pi's default

### Requirement: Preview and launch decision provenance

A preview SHALL evaluate a cached snapshot without refreshing usage, reserving capacity or starting a session. On launch, Argus SHALL persist the intended target and a safe reason while preserving the user's original model intent separately. A same-session resume SHALL NOT reevaluate quota or override a later in-session model choice. Observed model and configured route SHALL be labeled separately.

#### Scenario: Quota changes after preview

- **WHEN** a preview differs from the launch decision due to a newer snapshot or concurrent reservation
- **THEN** Argus SHALL present the applied launch decision as authoritative and preserve its reason

### Requirement: Compatibility cutover for existing backend tiers
Existing ordered/headroom tiers SHALL retain their configured data and semantics by default. The optional `launch_routing.legacy_mode = "shadow"` SHALL compare legacy and shared rankers using the same scored candidates with no additional probes or reservations. The explicit `"unified"` setting SHALL select the shared ranker when it agrees, and preserve the old result and log a divergence when it does not. Existing capability/account filters SHALL remain in force.

#### Scenario: A legacy policy is unchanged
- **WHEN** no migration setting is present, or `legacy_mode = "legacy"`
- **THEN** Argus SHALL continue using the legacy ranker and existing tier configuration

