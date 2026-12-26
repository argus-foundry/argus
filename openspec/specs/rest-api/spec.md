# REST API

## Purpose

The REST API exposes the Argus daemon's tasks, terminal sessions, configuration, git status, and uploads over HTTP so mobile devices and external scripts can drive the daemon remotely. It is designed for single-user remote control over Tailscale: it refuses to listen on untrusted LANs, authenticates every API request with a bearer token, and reserves destructive or configuration-mutating operations for the master token while allowing per-device tokens to perform per-task operations.
## Requirements
### Requirement: Network binding refuses untrusted networks

The server SHALL bind to the loopback address (`127.0.0.1`) and, when a Tailscale CGNAT address is detected, additionally bind to that address. It SHALL NEVER bind to `0.0.0.0`. Loopback binding is mandatory; if it cannot bind within the retry window the server SHALL return an error. Tailscale binding is best-effort: failure to detect or bind the Tailscale address SHALL leave the server running on loopback only rather than aborting startup.

#### Scenario: Loopback bind succeeds on the requested port

- **WHEN** the requested port is free
- **THEN** the server binds `127.0.0.1` on that port and reports the port it bound

#### Scenario: Requested port in use advances to the next port

- **WHEN** the requested port is already in use but a subsequent port within the retry window is free
- **THEN** the server binds the next free port and reports that actual port

#### Scenario: All candidate ports occupied

- **WHEN** every port in the retry window is occupied
- **THEN** the server returns an error explaining the bind failure that unwraps to the underlying syscall error

#### Scenario: Tailscale address resolves only legitimate CGNAT addresses

- **WHEN** Tailscale address discovery returns a non-CGNAT address such as `0.0.0.0`
- **THEN** the discovery result is rejected and treated as "no Tailscale address" so the server binds loopback only

### Requirement: Authenticated API access via bearer token or query param

Every `/api/*` route SHALL require authentication. The server SHALL accept either an `Authorization: Bearer <token>` header or a `?token=<token>` query parameter, with the header taking precedence. A request with no recognized token SHALL be rejected with 401. A small set of routes that the browser must fetch before login (the dashboard, the share target, vendored static assets, the PWA manifest, the service worker, and icons) SHALL be served without authentication.

#### Scenario: Valid master token accepted

- **WHEN** a request presents `Authorization: Bearer <master-token>`
- **THEN** the request is authenticated and tagged with `X-Argus-Auth: master`

#### Scenario: Missing or wrong token rejected

- **WHEN** a request to an `/api/*` route presents no token or an unrecognized token
- **THEN** the server responds 401 Unauthorized

#### Scenario: Query-param token accepted for EventSource

- **WHEN** a request presents a valid token only via the `?token=` query parameter and no Bearer header
- **THEN** the request is authenticated

#### Scenario: Bearer header wins over query param

- **WHEN** a request presents a valid Bearer header and a wrong `?token=` query parameter
- **THEN** the request is authenticated using the Bearer header

#### Scenario: Unauthenticated dashboard load

- **WHEN** a request hits the dashboard route or a vendored static asset without a token
- **THEN** the asset is served without requiring authentication

### Requirement: Per-device and plugin-scoped tokens

The server SHALL accept non-revoked per-device tokens persisted as SHA-256 hashes in addition to the master token. A device token (empty scope) SHALL be tagged `X-Argus-Auth: device`; a token bound to a non-empty scope SHALL be tagged `X-Argus-Auth: scope:<name>`. Revoked tokens SHALL be rejected. The plaintext token SHALL be returned only at mint time.

#### Scenario: Device token authenticates and is tagged device

- **WHEN** a request presents a valid, non-revoked device token
- **THEN** the request is authenticated and tagged `X-Argus-Auth: device`

#### Scenario: Plugin-scoped token tagged with its scope

- **WHEN** a request presents a valid token minted with scope `ludwig`
- **THEN** the request is authenticated and tagged `X-Argus-Auth: scope:ludwig`

#### Scenario: Revoked token rejected

- **WHEN** a request presents a token that has been revoked
- **THEN** the server responds 401 Unauthorized

### Requirement: Master-only gating for destructive and configuration endpoints

Endpoints that mutate shared configuration or act across all tasks SHALL require the master token: project CRUD, backend CRUD, the config snapshot read (`GET /api/config`), settings writes (`PUT /api/settings`), token minting/listing/revocation, stop-all sessions, prune-completed, and the cleanup-candidates clean endpoint. A request authenticated with a device token or a plugin-scoped token SHALL be rejected with 403 for these endpoints. The curated settings read (`GET /api/settings`) SHALL remain available to any authenticated token, including device tokens. Per-task operations (stop, delete, archive, rename, set-status, write input) SHALL remain available to any authenticated token. The cleanup-candidates compute-trigger and list (read) endpoints are NOT master-gated — they are read/trigger operations available to any authenticated token, matching the per-task-operation tier rather than the bulk-mutation tier.

#### Scenario: Device token rejected from a master-only endpoint

- **WHEN** a request authenticated as `device` calls a master-only endpoint such as stop-all, token minting, project/backend CRUD, or the cleanup-candidates clean endpoint
- **THEN** the server responds 403 Forbidden

#### Scenario: Master token permitted

- **WHEN** a request authenticated as `master` calls a master-only endpoint
- **THEN** the endpoint executes and returns its normal success status

#### Scenario: Plugin scope token does not satisfy master

- **WHEN** a request authenticated as `scope:<plugin>` calls a master-only endpoint
- **THEN** the server responds 403 Forbidden

#### Scenario: Device token allowed for per-task operations

- **WHEN** a request authenticated as `device` calls a per-task operation such as stop or delete
- **THEN** the operation executes (subject to task existence)

#### Scenario: Settings read available to a device token

- **WHEN** a request authenticated as `device` calls `GET /api/settings`
- **THEN** the server returns the curated settings view (the read is not master-gated)

#### Scenario: Device token allowed to trigger or read cleanup-candidate classification

- **WHEN** a request authenticated as `device` calls the cleanup-candidates compute-trigger or list endpoint
- **THEN** the operation executes normally — only the clean endpoint is master-gated

### Requirement: Task creation

The server SHALL create a task from a JSON body containing `prompt`, `project`, and optional `name`, `backend`, and `sandbox_override` fields. `project` SHALL be required. At least one of `name` or `prompt` SHALL be required. When `name` is empty it SHALL be synthesized from the prompt (first 40 characters, newlines/tabs replaced with spaces) and an asynchronous rename may follow. A `backend` that is not configured SHALL be rejected before any worktree is created. A `sandbox_override` that is not one of `""`, `"enabled"`, or `"disabled"` SHALL be rejected before any worktree is created. On success the server SHALL respond 201 with the new task id, name, and status. Requests with a `multipart/form-data` body SHALL additionally accept file attachments.

#### Scenario: Creates a task

- **WHEN** a valid create request with name, prompt, and project is submitted
- **THEN** the server responds 201 with the task id and name

#### Scenario: Missing project rejected

- **WHEN** a create request omits `project`
- **THEN** the server responds 400 Bad Request

#### Scenario: Missing name and prompt rejected

- **WHEN** a create request supplies neither `name` nor `prompt`
- **THEN** the server responds 400 Bad Request

#### Scenario: Unknown backend rejected

- **WHEN** a create request names a backend that is not configured
- **THEN** the server responds 400 Bad Request

#### Scenario: Backend override persists to the task

- **WHEN** a create request names a configured backend
- **THEN** the created task records that backend

#### Scenario: Sandbox override persists to the task

- **WHEN** a create request sets `sandbox_override` to `"enabled"` or `"disabled"`
- **THEN** the created task records that override and it is reflected in the task's resolved sandbox state

#### Scenario: Invalid sandbox override rejected

- **WHEN** a create request sets `sandbox_override` to a value other than `""`, `"enabled"`, or `"disabled"`
- **THEN** the server responds 400 Bad Request

### Requirement: Explicit task model is validated before creation

When a create request carries a non-empty `model`, the server SHALL validate it against the resolved backend (after backend resolution) before any worktree, database row, or session is created. A backend with a configured `models` list SHALL accept exactly that list; a backend with a curated family list SHALL accept exactly that list; a backend with neither SHALL accept any identifier. A rejected model SHALL produce 422 with `{"error":"model is not allowed for resolved backend","code":"model_not_allowed","backend":<name>,"requested_model":<id>,"allowed_models":[...]}`. The same validation SHALL apply to JSON and multipart creation. An empty `model` SHALL always pass.

#### Scenario: Curated backend rejects unknown model
- **WHEN** a create request names a curated backend and a model outside its list
- **THEN** the server responds 422 with code `model_not_allowed` and no task or worktree exists

#### Scenario: Freeform backend accepts custom model
- **WHEN** a create request names a backend with no configured or curated list and any model
- **THEN** the task is created and records that model

### Requirement: Task listing and retrieval with runtime idle state

The server SHALL list tasks and SHALL support optional filtering by `status`, `project`, and `archived` (`0`/default excludes archived, `1` returns only archived, `all` returns both). For each task the server SHALL derive `live`, true whenever the runner holds an input-addressable session and no kill+resume restart is pending, regardless of workflow status, and `idle`, true only when the session is live and waiting for input; an absent session SHALL NOT be reported idle. A pending restart SHALL report `live`, `idle` and `needs_input` all false. `needs_input` SHALL require a live `in_progress` session. Retrieving a task that does not exist SHALL return 404.

#### Scenario: Lists all non-archived tasks

- **WHEN** a list request omits the archived filter
- **THEN** the server returns the non-archived tasks

#### Scenario: Live busy in_review task

- **WHEN** an `in_review` task has a live, non-idle session
- **THEN** its entry reports `live: true` and no `idle`

#### Scenario: Absent session is not idle

- **WHEN** a task of any status has no session
- **THEN** its entry reports `live: false` and no `idle`

#### Scenario: Pending restart never advertises input

- **WHEN** a live task has a pending kill+resume restart
- **THEN** its entry reports `live: false`, no `idle` and no `needs_input`

#### Scenario: Filter by status and project

- **WHEN** a list request supplies `status` and/or `project` filters
- **THEN** only tasks matching the filters are returned

#### Scenario: Get a missing task

- **WHEN** a get request names a task id that does not exist
- **THEN** the server responds 404 Not Found

### Requirement: Task lifecycle transitions

Stopping a task SHALL stop its session (if any) and set its status to `in_review`. Resuming a task SHALL start or reattach a session and set status to `in_progress`, except that an actively-working (non-idle, live-session) `in_progress` task SHALL be refused with 409; idle or ghost `in_progress` tasks SHALL be resumed (healed) rather than refused. Setting status SHALL accept only `pending`, `in_progress`, `in_review`, `complete` and reject any other value. Renaming SHALL require a non-empty name. Deleting SHALL remove the task, its session, logs, and worktree/branch. Forking SHALL create a new task inheriting the source's prompt/project/backend when not overridden. All of these SHALL return 404 when the target task does not exist.

#### Scenario: Stop flips status to in_review

- **WHEN** a stop request targets an existing `in_progress` task
- **THEN** the session is stopped and the task status becomes `in_review`

#### Scenario: Resume refuses an actively-running task

- **WHEN** a resume request targets an `in_progress` task with a live, non-idle session
- **THEN** the server responds 409 Conflict

#### Scenario: Resume heals a desynced live session

- **WHEN** a resume request targets a task whose DB row drifted off `in_progress` while a live session still exists
- **THEN** the server reattaches, re-syncs the row to `in_progress`, and reports the resume as healed

#### Scenario: Set status rejects unknown value

- **WHEN** a set-status request supplies a status outside the allowed set
- **THEN** the server responds 400 Bad Request

#### Scenario: Rename rejects empty name

- **WHEN** a rename request supplies a blank name
- **THEN** the server responds 400 Bad Request

#### Scenario: Delete removes the worktree and branch

- **WHEN** a delete request targets a task with a worktree and branch
- **THEN** the task is removed and its worktree directory and branch are cleaned up

#### Scenario: Fork requires a project

- **WHEN** a fork request omits a project and the source task has none
- **THEN** the server responds 400 Bad Request

#### Scenario: Lifecycle action on a missing task

- **WHEN** a stop, resume, rename, set-status, archive, or delete request names a task id that does not exist
- **THEN** the server responds 404 Not Found

### Requirement: Terminal output, input, and resize

The server SHALL return a task's terminal output, preferring the on-disk session log and falling back to the live ring buffer, advertising a resume cursor (`X-Output-Total`) and source (`X-Source`) so a client can resume a stream without gap or overlap. A task with neither a log nor a live session SHALL return 404 for output. Writing input and reading/setting PTY size SHALL require a live session and return 404 otherwise. Resize SHALL reject zero dimensions and dimensions out of range (greater than 1000).

Writing input SHALL accept an optional origin indicator distinguishing human-typed input from system-injected input (see the `agent-execution` capability). The indicator SHALL default to human origin when absent — the endpoint's only behavior before this indicator existed — so every pre-existing caller (including plugin-scoped tokens that never learn about the indicator) is unaffected. Only a recognized system-origin value SHALL classify the write as system-injected; any other value SHALL also default to human origin.

#### Scenario: Output served from the on-disk log with resume cursor

- **WHEN** an output request targets a task that has a session log on disk
- **THEN** the server returns the log tail, sets `X-Source: log`, and sets `X-Output-Total` to the full log size

#### Scenario: Tail bound does not change the resume cursor

- **WHEN** an output request asks for a tail smaller than the full log
- **THEN** the body is the requested tail but `X-Output-Total` still advertises the full file size

#### Scenario: No log and no session

- **WHEN** an output request targets a task with no log file and no live session
- **THEN** the server responds 404 Not Found

#### Scenario: Input or size without a live session

- **WHEN** a write-input, get-size, or resize request targets a task with no live session
- **THEN** the server responds 404 Not Found

#### Scenario: Resize rejects invalid dimensions

- **WHEN** a resize request supplies zero or out-of-range dimensions on a live session
- **THEN** the server responds 400 Bad Request

#### Scenario: Absent origin indicator defaults to human origin

- **WHEN** a write-input request carries no origin indicator
- **THEN** the write is classified as human origin, advancing both the session's work-cycle and user-input timestamps

#### Scenario: System-origin indicator classifies the write as system-injected

- **WHEN** a write-input request carries the recognized system-origin indicator
- **THEN** the write is classified as system origin, advancing only the session's work-cycle timestamp

### Requirement: Configuration CRUD for projects and backends

The server SHALL expose master-only CRUD for projects and backends. Creating a project SHALL require non-empty name and path; creating a backend SHALL require non-empty name and command; updating a backend SHALL require a non-empty command. The full configuration snapshot SHALL be retrievable (master-only) and SHALL include defaults, backends, and projects.

#### Scenario: Create a backend

- **WHEN** a master request creates a backend with name and command
- **THEN** the backend is persisted and the server responds 201

#### Scenario: Create backend rejects empty name

- **WHEN** a master request creates a backend with an empty name
- **THEN** the server responds 400 Bad Request

#### Scenario: Config snapshot includes core sections

- **WHEN** a master request reads the configuration snapshot
- **THEN** the response contains defaults, backends, and projects

### Requirement: Git status and diff are path-traversal safe

The server SHALL return git status, file diff, and file-tree listings scoped to a task's worktree. These SHALL return 404 when the task is unknown or has no assigned worktree. Git status and diff SHALL return 500 when the assigned worktree is missing or not a usable repository; an unborn HEAD alone SHALL NOT be a collection error. Diff and file-tree path parameters SHALL reject absolute paths and any path containing `..` with 400, so the diff cannot be coerced into reading files outside the worktree.

#### Scenario: Diff rejects absolute or dotdot paths

- **WHEN** a git-diff request supplies an absolute path or a path containing `..`
- **THEN** the server responds 400 Bad Request

#### Scenario: Git status for an unknown worktree

- **WHEN** a git-status request targets a task with no worktree
- **THEN** the server responds 404 Not Found

#### Scenario: Assigned worktree is not a usable repository

- **WHEN** status or a file diff is requested for an assigned worktree that is missing or not a repository
- **THEN** the server responds 500 rather than returning an empty or synthetic success

### Requirement: File uploads enforce size and count caps

The server SHALL accept multipart file uploads (per task and at task creation) and SHALL enforce a per-file cap of 100 MB, a per-request total cap of 250 MB, and a maximum of 20 files. Uploaded filenames SHALL be sanitized (directory components, control characters, bidi overrides, and leading dashes removed) and written into the worktree without clobbering existing files (auto-suffixed). Oversize or too-many uploads SHALL return 413; empty or invalid-name parts SHALL return 400.

#### Scenario: Oversize attachment rejected

- **WHEN** an upload contains a file exceeding the per-file or per-request size cap, or exceeds the file count cap
- **THEN** the server responds 413 Request Entity Too Large

#### Scenario: Empty or invalid attachment name rejected

- **WHEN** an upload contains an empty file part or a part whose name sanitizes to nothing
- **THEN** the server responds 400 Bad Request

#### Scenario: Filename collision auto-suffixed

- **WHEN** an uploaded file's sanitized name already exists in the destination directory
- **THEN** the saved file is given a numeric suffix so the existing file is not overwritten

### Requirement: Settings partial update is master-only

The server SHALL return a curated settings view (sandbox, KB, API, defaults) and SHALL apply partial updates where each absent section means "leave unchanged". Settings updates SHALL require the master token. Apple-event bundle IDs SHALL be filtered through validation before persistence so invalid entries are dropped. Log retrieval SHALL be limited to the whitelisted log names and SHALL return an empty body rather than 404 when a log file does not yet exist.

#### Scenario: Settings update requires master

- **WHEN** a settings update is requested without the master token
- **THEN** the server responds 403 Forbidden

#### Scenario: Missing log file returns empty body

- **WHEN** a log read targets a whitelisted log that does not yet exist on disk
- **THEN** the server responds 200 with an empty body

#### Scenario: Unknown log name rejected

- **WHEN** a log read targets a name that is not whitelisted
- **THEN** the server responds 400 Bad Request

### Requirement: Hera orchestration roster endpoint

The REST API SHALL expose `GET /api/hera`, a read-only endpoint returning the Hera orchestration roster: a list of orchestrators — each with `id`, `name`, `pinned`, `archived`, `kanban_status` (`active`/`backlog`/`blocked`/`done`), `subtree_cost_usd`, `bridge_parent_orch_id` and `bridge_parent_role_id` (both null when the orchestrator is top-level, both set to the parent orchestrator/role when it is nested beneath another orchestrator via a worker→coordinator bridge), `subtree_needs_input` (a boolean rollup, true when any role in the orchestrator's subtree needs input), and its non-freelance `roles` — plus a top-level `freelance` list of hoisted freelance roles. Each role SHALL carry `role_id`, `orch_id`, `name`, `kind` (`coordinator`/`worker`/`freelance`), `status` (`idle`/`working`/`blocked`/`done`, or empty when no status row exists), `task_id`, `task_name`, `task_status`, `live`, `ready_to_close`, `archived`, `needs_input` (a boolean mirroring the same daemon-authoritative idle-detection signal that drives `GET /api/tasks` and the SSE events stream), `tokens_input`, `tokens_cache_write_1h`, `tokens_cache_write_5m`, `tokens_cache_read`, `tokens_output`, and `cost_usd` (omitted or null when the role's resolved model has no rate-table entry for its accrued usage, or when its token totals are all zero — see `cost-estimation`). Both `cost_usd` and `subtree_cost_usd` SHALL be the PERSISTED, already-priced `cost_usd_accrued` values described in `cost-estimation`'s accrual-time-stamping requirement — the endpoint SHALL NOT compute or reprice cost against a live rate table on read. The endpoint MUST be authenticated like every other `/api/*` route. The handler MUST source all data from the database; nesting/bridging computation (canonical-parent resolution, `bridge_parent_orch_id`/`bridge_parent_role_id`, `subtree_needs_input`) MUST use the shared, tview-free `internal/hera/model` package rather than importing `internal/tui/hera` directly, keeping tview/tcell out of the API binary.

**Scope note (unchanged from prior scope):** `subtree_cost_usd` at THIS endpoint SHALL still be the sum of the orchestrator's OWN roles' cost only (every kind, including nuked ones) — it SHALL NOT recurse into orchestrators nested beneath it, even though `bridge_parent_orch_id` now exposes the same underlying bridge relationship. Extending `subtree_cost_usd` itself to recurse remains a separate, still-deferred follow-up; this change does not alter that field's semantics, only adds the new nesting/needs-input fields alongside it.

`kanban_status` continues to be emitted as-is for every orchestrator regardless of nesting (a nested orchestrator's own, rail-inert `kanban_status` value is still visible in its envelope) — but a client can now distinguish top-level from nested orchestrators itself via `bridge_parent_orch_id`, rather than needing to infer it. `subtree_cost_usd`, `bridge_parent_orch_id`/`bridge_parent_role_id`, `subtree_needs_input`, `needs_input`, and every per-role cost/token field are read-only: mutating any of them directly is out of scope — `GET /api/hera` stays read-only in every field; mutations go through the dedicated endpoints in "Hera mutation endpoints".

These fields SHALL be populated regardless of which client renders them: the native TUI itself reads through this endpoint in `--remote` mode, and the web SPA renders no nesting/needs-input Hera UI yet (an explicit, separately-tracked follow-up, not a reason to omit the data here).

Derived from: `internal/api/hera.go` (`heraOrchJSON`, `heraRoleJSON`, `handleHera`), `internal/hera/model` (`BuildModel`, extracted from the former `internal/tui/hera/model.go`).

#### Scenario: Empty roster

- **WHEN** an authenticated client requests `/api/hera` with no orchestrators present
- **THEN** the response is `{"orchestrators": [], "freelance": []}`

#### Scenario: Bound role surfaces task fields

- **WHEN** a role has a live binding
- **THEN** that role appears under the orchestrator's `roles` with `live: true`, its hera `status`, and the bound task's `task_id`/`task_name`/`task_status`

#### Scenario: ready_to_close surfaces from task_meta

- **WHEN** a bound role's task carries `meta:hera.ready_to_close=true`
- **THEN** its `ready_to_close` field is `true`

#### Scenario: kanban_status defaults to active

- **WHEN** an orchestrator has never had its kanban status explicitly set
- **THEN** its envelope's `kanban_status` field reads `"active"`

#### Scenario: kanban_status reflects an explicit value

- **WHEN** an orchestrator's kanban status has been set to `"blocked"`
- **THEN** its envelope's `kanban_status` field reads `"blocked"`

#### Scenario: Missing or invalid auth is rejected

- **WHEN** `/api/hera` is requested without a valid bearer token or `?token=`
- **THEN** the request is rejected before any data is read

#### Scenario: A role's cost fields reflect its accumulated token totals

- **WHEN** a role's live or ended binding carries nonzero raw token totals and a nonzero persisted `cost_usd_accrued`
- **THEN** the role's JSON carries those five token totals and its persisted `cost_usd`, with no rate-table lookup performed by this endpoint

#### Scenario: An unmeasured role carries no cost figure

- **WHEN** a role's token totals are all zero, or its resolved model has no rate-table entry
- **THEN** its `cost_usd` field is omitted or null, not `0`

#### Scenario: An orchestrator's subtree_cost_usd sums its own roles, including a nuked one

- **WHEN** an orchestrator has two roles with recorded cost, one of which has since been nuked
- **THEN** its `subtree_cost_usd` field includes both — the live role's and the nuked role's

#### Scenario: subtree_cost_usd does not recurse into a nested sub-coordinator

- **WHEN** an orchestrator bridges to a nested sub-coordinator via a worker row, and that nested orchestrator has its own recorded cost
- **THEN** THIS orchestrator's `subtree_cost_usd` reflects only its own roles' cost — the nested orchestrator's cost is NOT added in (see the scope note above; the TUI's local-mode `Model.SubtreeCostUSD` computes the full recursive figure separately, not through this endpoint)

#### Scenario: A top-level orchestrator carries no bridge parent

- **WHEN** an orchestrator has no worker role bridging into it from another orchestrator
- **THEN** its `bridge_parent_orch_id` and `bridge_parent_role_id` fields are both null

#### Scenario: A nested orchestrator surfaces its bridge parent

- **WHEN** an orchestrator is nested beneath another orchestrator's worker role via a coordinator bridge
- **THEN** its `bridge_parent_orch_id` and `bridge_parent_role_id` identify that parent orchestrator and role

#### Scenario: subtree_needs_input rolls up from any role in the subtree

- **WHEN** any role within an orchestrator's subtree (including nested sub-orchestrators reached via bridges) currently needs input
- **THEN** that orchestrator's `subtree_needs_input` field is `true`

#### Scenario: A role's needs_input mirrors the daemon's idle-detection signal

- **WHEN** a role's bound task is flagged by the daemon's idle-detection system as needing input
- **THEN** that role's `needs_input` field is `true`, and `false` otherwise

### Requirement: Hera roster resolved model choices

Every role in `GET /api/hera` SHALL carry `archetype` and `model_resolution` with `requested_model`, `effective_model` (null when the CLI picks its own default or resolution is unavailable, never a fabricated ID), `effort`, `source` (`task_override`, `profile`, `backend_default`, `cli_default`, `unavailable`), `basis` (`current_config` for a bound role, `planned_intent` for an unbound one), `profile`, and `warning` (null or a safe message). Resolution SHALL use `agent.ResolveModel` precedence through the shared `internal/hera/tiering` package, SHALL NOT expose filesystem paths or credentials, and SHALL NOT claim a current-config result is an observed running model.

#### Scenario: Requested and effective differ
- **WHEN** a bound task has an invalid `model` override and a valid profile
- **THEN** `requested_model` is the override, `effective_model` is the profile's model, and `source` is `profile`

#### Scenario: Unbound planned role
- **WHEN** a role has no binding
- **THEN** `basis` is `planned_intent`

#### Scenario: Missing profile
- **WHEN** an explicitly bound profile is missing or invalid
- **THEN** `warning` is `profile "<name>" missing or invalid` and the roster still returns 200

### Requirement: Hera roster context measurements

Every role in `GET /api/hera` SHALL carry `context`, null when the bound task has no valid `context_size` observation. Otherwise it SHALL carry `tokens`, `denominator_tokens`, `denominator_kind` (`worker_window` for worker/freelance, `coordinator_recycle_budget` for coordinators), `percent` clamped to 0-100, and `observed_at`. `observed_at` SHALL stay null unless the producer supplies a verified timestamp. A malformed observation SHALL yield `context: null` for that role only. All measurements SHALL arrive in the single roster response, with no per-role transcript reads.

#### Scenario: Worker versus coordinator denominator
- **WHEN** a worker and a coordinator each report 120000 tokens
- **THEN** the worker's percent uses `worker_context_window` and the coordinator's uses `coordinator_context_budget`

#### Scenario: Unavailable is not zero
- **WHEN** a role has no, or unparseable, `context_size`
- **THEN** `context` is null

#### Scenario: Missing budget
- **WHEN** the applicable budget is not positive
- **THEN** `tokens` is retained and `denominator_tokens` and `percent` are null

### Requirement: Reliable pane-delivery endpoint

The system SHALL expose a `POST /api/tasks/{id}/notify` endpoint that registers a text delivery for the named task via the reliable notify service. The request body SHALL require `text` (non-empty string), `submit` (must be `true`), and `delivery_id` (non-empty identifier, max 128 bytes, alphanumeric and `-_` only). An optional `deadline_ms` field controls the delivery deadline in milliseconds (default 300,000; minimum 1,000; maximum 3,600,000). The endpoint SHALL be callable by any authenticated token (master, device, or plugin-scoped). On success it SHALL return the delivery_id and its current state (`"submitted"` or `"pending"`). Re-posting a previously submitted delivery_id SHALL be idempotent (200 with state `"submitted"`).

#### Scenario: Delivery registered and pending

- **WHEN** a client posts a valid notify request for a task whose session is not yet idle
- **THEN** the endpoint returns 202 with `{"delivery_id": "...", "state": "pending"}`

#### Scenario: Delivery submitted inline (session already idle and unfocused)

- **WHEN** a client posts a valid notify request for a task that is idle and unfocused at request time
- **THEN** the endpoint returns 202 with `{"delivery_id": "...", "state": "submitted"}`

#### Scenario: Re-post of submitted delivery_id is idempotent

- **WHEN** a client posts a notify request with a delivery_id that was already submitted
- **THEN** the endpoint returns 200 with `{"delivery_id": "...", "state": "submitted"}` without re-injecting

#### Scenario: Missing or invalid fields rejected

- **WHEN** a client posts a notify request with missing text, missing delivery_id, or `submit` not `true`
- **THEN** the endpoint returns 400 with an error identifying the missing or invalid field

#### Scenario: Delivery_id format rejected

- **WHEN** a client posts a notify request with a delivery_id containing characters outside alphanumeric and `-_`
- **THEN** the endpoint returns 400

#### Scenario: Task not found

- **WHEN** a client posts a notify request for a task ID that does not exist
- **THEN** the endpoint returns 404

#### Scenario: Any authenticated token accepted

- **WHEN** a request authenticated with a device token or a plugin-scoped token posts to this endpoint
- **THEN** the request is accepted (not rejected as master-only)

### Requirement: Cancel pane-delivery endpoint

The system SHALL expose a `DELETE /api/tasks/{id}/notify/{delivery_id}` endpoint that cancels a pending delivery registered via the notify endpoint. If the delivery is pending, it SHALL be removed and the response SHALL indicate `cancelled: true`. If the delivery is not found (already submitted or never registered), the response SHALL indicate `cancelled: false` and return 200 (idempotent).

#### Scenario: Pending delivery cancelled

- **WHEN** a client calls DELETE for a delivery_id that is currently pending
- **THEN** the response is `{"delivery_id": "...", "cancelled": true}` and no further PTY write occurs for that delivery

#### Scenario: Already-submitted delivery cancel is a no-op

- **WHEN** a client calls DELETE for a delivery_id that was already submitted
- **THEN** the response is `{"delivery_id": "...", "cancelled": false}` with 200 (no error)

#### Scenario: Unknown delivery_id is a no-op

- **WHEN** a client calls DELETE for a delivery_id that was never registered
- **THEN** the response is `{"delivery_id": "...", "cancelled": false}` with 200 (no error)

#### Scenario: Any authenticated token accepted

- **WHEN** a request authenticated with a device token or plugin-scoped token calls DELETE on this endpoint
- **THEN** the request is accepted (not rejected as master-only)

### Requirement: System metrics endpoint

The API SHALL expose a read-only `GET /api/system-metrics` endpoint, authenticated
like other API routes, that returns a snapshot of host-system load: overall CPU
utilization percent, the 1/5/15-minute load average, total/used/available memory
with percent, total/used swap with percent, total/used/free disk for the filesystem
holding the Argus data directory (`~/.argus`) along with that path, the Argus
process resident memory, host uptime, and the count of active and idle agent
sessions. Each metric SHALL carry an availability indicator so a metric the host
platform cannot supply is reported as unavailable rather than failing the whole
response. Metrics SHALL be sampled by a background collector on its own interval and
served from cache so requests return promptly and CPU deltas are accurate; the
session counts SHALL be read live at request time.

#### Scenario: Authenticated request returns a metrics snapshot
- **WHEN** an authenticated `GET /api/system-metrics` request is made
- **THEN** the response is 200 OK with a JSON body containing CPU, memory, swap, disk, process, uptime, and session-count fields

#### Scenario: Unauthenticated request is rejected
- **WHEN** a `GET /api/system-metrics` request is made without a valid token
- **THEN** the response is 401 Unauthorized

#### Scenario: Unavailable metric degrades gracefully
- **WHEN** the host platform cannot supply a particular metric (e.g. load average)
- **THEN** that field is marked unavailable in the response and the remaining metrics are still returned with 200 OK

#### Scenario: Session counts are read live
- **WHEN** the snapshot is served
- **THEN** the active/idle session counts reflect the runner's current state at request time, not the cached sample time

### Requirement: Cleanup-candidate classification endpoints

The system SHALL expose endpoints to trigger and read an on-demand, daemon-side classification of tasks matching the stuck-task predicate (`archived=1`, `status=in_review`, no live Hera binding): `POST /api/maintenance/cleanup-candidates/compute` starts a background classification pass (a no-op if one is already in flight) covering eligible tasks without a cached verdict or with a non-terminal (not-safe) cached verdict, and `GET /api/maintenance/cleanup-candidates` returns the current cached results plus a `computing` flag. Classification SHALL run entirely server-side (the merge-safety classifier), never on the calling client. Results SHALL be cached (surviving a daemon restart) so repeat calls do not re-spend the shared GitHub GraphQL budget on already-confirmed-safe tasks.

#### Scenario: Compute starts a background pass
- **WHEN** `POST /api/maintenance/cleanup-candidates/compute` is called and no computation is currently running
- **THEN** the server starts a background classification pass and returns immediately without waiting for it to finish

#### Scenario: Compute is idempotent while running
- **WHEN** `POST /api/maintenance/cleanup-candidates/compute` is called while a computation is already in flight
- **THEN** the server does not start a second concurrent pass

#### Scenario: List reflects cached results and in-flight status
- **WHEN** `GET /api/maintenance/cleanup-candidates` is called
- **THEN** the response includes every currently-eligible task's last cached classification (tier, safe/not-safe, reason) and a `computing` flag reflecting whether a pass is currently running

#### Scenario: Safe verdicts are cached as terminal
- **WHEN** a task's cached verdict is confirmed-safe
- **THEN** a subsequent compute pass does not re-classify it (no repeat GraphQL cost for that task)

#### Scenario: Not-safe verdicts are re-checked on the next compute
- **WHEN** a task's cached verdict is not-confirmed
- **THEN** a subsequent compute pass re-classifies it, since a later merge could change the outcome

### Requirement: Cleanup-candidate clean endpoint is master-only, immediate, and snapshot-scoped

`POST /api/maintenance/cleanup-candidates/clean` SHALL require the master token (an across-all-tasks bulk mutation). It SHALL accept a `scope` of `safe` or `all`, and SHALL act on the currently cached classification snapshot (not a fresh live re-classification), immediately deleting each matching task's row, worktree, and branch via the same guarded deletion primitive the `Ctrl+R` prune-completed flow uses (see the `worktree-management` capability's explicit-ID-list pruning mode) — no intermediate status-flip step, no requirement for a subsequent manual prune. Before deleting each task it SHALL re-verify the task still matches the stuck-task predicate and the live-Hera-binding guard, and SHALL skip (not error) any that no longer do.

#### Scenario: Device token rejected
- **WHEN** a request authenticated as `device` or `scope:<plugin>` calls the clean endpoint
- **THEN** the server responds 403 Forbidden

#### Scenario: Safe-only scope only deletes confirmed-safe tasks
- **WHEN** the master token calls clean with `scope: "safe"`
- **THEN** only tasks whose cached verdict is confirmed-safe are deleted (row, worktree, branch); not-safe tasks are untouched

#### Scenario: All scope deletes every listed candidate
- **WHEN** the master token calls clean with `scope: "all"`
- **THEN** every currently cached candidate (safe and not-safe) is deleted

#### Scenario: A task that no longer qualifies is skipped, not errored
- **WHEN** clean processes a cached candidate whose task has since stopped matching the stuck-task predicate or the live-binding guard
- **THEN** that task is skipped without aborting or erroring the rest of the batch

#### Scenario: Clean acts on the reviewed snapshot, not a fresh classification
- **WHEN** clean runs
- **THEN** it uses the classification results already returned by the most recent `GET /api/maintenance/cleanup-candidates` call, not a newly computed pass

#### Scenario: Clean is immediate, with no separate later step
- **WHEN** clean completes for a scope
- **THEN** the deleted tasks' rows, worktrees, and branches are gone at that point — no further manual action (e.g. a separate prune-completed run) is needed to finish the cleanup

### Requirement: Claude session listing and switching endpoints

The system SHALL expose a `GET /api/tasks/{id}/claude-sessions` endpoint that lists the named task's available Claude sessions (via `internal/claudesession.List`, keyed on the task's worktree) and a `POST /api/tasks/{id}/claude-session` endpoint that switches the task to a different session, mirroring the TUI's `ctrl+r` session-switcher flow (`internal/tui/app.go`'s `openSessionPickerModal`/`switchSession`). Both endpoints SHALL be callable by any authenticated token (master, device, or plugin-scoped) and SHALL be restricted to Claude-backed tasks (matching the TUI's own backend-family session-switcher guard) — a non-Claude-backed task returns 400 rather than an empty or garbage session list.

#### Scenario: List sessions for a Claude-backed task

- **WHEN** a client calls `GET /api/tasks/{id}/claude-sessions` for a Claude-backed task
- **THEN** the response is 200 with `{"sessions": [{"id", "title", "branch", "pr_ref", "mod_time", "size_bytes"}, ...], "current_session_id": "..."}`, newest session first

#### Scenario: List sessions for a non-Claude-backed task

- **WHEN** a client calls `GET /api/tasks/{id}/claude-sessions` for a task whose resolved backend is Codex, Pi, or Opencode
- **THEN** the response is 400 identifying that session listing is Claude-only

#### Scenario: Switch to a different session

- **WHEN** a client posts `{"session_id": "<id>"}` to `POST /api/tasks/{id}/claude-session` for a Claude-backed task, where `<id>` differs from the task's current session
- **THEN** the task's stored session ID is updated to `<id>`, any live session for the task is stopped and restarted (or started fresh if none was running) resuming with `<id>`, and the response is 200 with `{"status": "switched", "pid": <int>}`

#### Scenario: Switch to the already-active session is a no-op

- **WHEN** a client posts the task's current session ID to `POST /api/tasks/{id}/claude-session`
- **THEN** no session is stopped or restarted and the response is 200 with `{"status": "unchanged"}`

#### Scenario: Switch for a non-Claude-backed task or unknown session ID

- **WHEN** a client posts to `POST /api/tasks/{id}/claude-session` for a non-Claude-backed task, or with a missing/empty `session_id`
- **THEN** the response is 400

#### Scenario: Task not found

- **WHEN** a client calls either endpoint for a task ID that does not exist
- **THEN** the response is 404

#### Scenario: Any authenticated token accepted

- **WHEN** a request authenticated with a device token or a plugin-scoped token calls either endpoint
- **THEN** the request is accepted (not rejected as master-only)

### Requirement: Accounts exposed over REST

`POST /api/tasks` (JSON and multipart) SHALL accept an optional `account` (unknown name, or an account that does not support an explicitly requested backend → 400) and task JSON SHALL include `account` and `account_routed`. `GET /api/accounts` SHALL return a bare JSON array, `default` first then configured accounts by name, of `{name, label, claude_config_dir, codex_home, supports: {claude, codex}, is_default, logged_in, email?, org?, plan?, codex_logged_in?, usage?}`. An optional `?project=` SHALL make `is_default` mark that project's resolved default. The `logged_in` / `email` / `org` / `plan` fields describe the Claude login (best-effort, empty for an account without `claude_config_dir`); `codex_logged_in` is omitted when unknown or when the account has no `codex_home`. `usage` SHALL carry the account's currently valid Claude readings as `{five_hour_pct?, five_hour_resets_at?, weekly_pct?, weekly_resets_at?}` and SHALL be omitted when none is valid. Sign-in lookups SHALL run under a short budget and degrade rather than fail. The endpoint SHALL never return credentials. `GET /api/skills` SHALL accept optional `account` and `task` parameters selecting whose Claude config dir to read skills from (unknown account or task → 400; no `claude_config_dir` → `~/.claude`).

#### Scenario: Unknown account on create
- **WHEN** a client POSTs `account: "nope"`
- **THEN** the response is 400 and no task is created

#### Scenario: Account lacking the requested backend's tool
- **WHEN** a client POSTs `backend` naming a codex backend and `account` naming a Claude-only account
- **THEN** the response is 400 and no task is created

#### Scenario: Project-aware default
- **WHEN** a client requests `GET /api/accounts?project=acme` and `project_accounts` maps `acme` to `work`
- **THEN** only `work` has `is_default: true`

#### Scenario: Usage reported
- **WHEN** `default` has a valid reading of 100% for its 5-hour window resetting at 17:40
- **THEN** the `default` entry's `usage.five_hour_pct` is 100 and `usage.five_hour_resets_at` is 17:40

### Requirement: Hera mutation endpoints

The REST API SHALL expose authenticated POST endpoints under `/api/hera` for nuke (orchestrator cascade and role), archive/unarchive, pin/unpin, rename, role-status set, and orchestrator kanban-status set. Nuke endpoints SHALL require the master token. Every endpoint SHALL act on an explicit orchestrator or role id (never a bare task id), SHALL NEVER hard-delete a hera row (nuke stamps `nuked_at`), and SHALL return 404 for an unknown id, 409 on a name conflict, and 400 for an invalid status/kanban value or a kanban change on a nested orchestrator. A nuke SHALL end bindings as `user_deleted`, archive sole-bound tasks, preserve tasks bound outside the subtree, and delegate worktree reclaim to `ReconcileHeraReclaims`. `GET /api/hera/orchestrators/{id}/nuke-preview` SHALL return the counts the nuke would act on without mutating anything.

#### Scenario: Nuke cascades the subtree
- **WHEN** a master-token client POSTs `/api/hera/orchestrators/{id}/nuke` for an orchestrator with a nested sub-orchestrator
- **THEN** both orchestrators and all their roles are stamped nuked and disappear from `GET /api/hera`

#### Scenario: Non-master token rejected
- **WHEN** a non-master token POSTs a nuke endpoint
- **THEN** the response is 403 and nothing changes

#### Scenario: Multi-bound task preserved
- **WHEN** a nuked role's task is also live-bound under an orchestrator outside the subtree
- **THEN** the task, its session and worktree are left untouched; only the role row is nuked

#### Scenario: Hiding a worker stops its session
- **WHEN** a client archives a worker role with a live session
- **THEN** the role is archived and the session stopped; unarchive never touches a session

### Requirement: Settings update validates global extra-write paths

`PUT /api/settings` SHALL respond 400 and persist nothing when any `sandbox.extra_write` entry is `/`, is neither absolute nor `~/`-prefixed, contains a comma, or contains a control character, or is not a clean path (`.`, `..` or `//` segments, or `~/` alone). The same rule SHALL apply to a project's `sandbox.extra_write` on `POST/PUT /api/projects`.

#### Scenario: Rejecting a root grant

- **WHEN** a master-token client sends `{"sandbox":{"extra_write":["/"]}}`
- **THEN** the response is 400 and the stored list is unchanged

### Requirement: Backend listing carries family metadata

`GET /api/backends` SHALL include, per configured backend, its family `kind` (`claude`, `codex`, `pi`, `opencode`, `antigravity`, or empty for custom), a `label` (the family's human label when the backend is named after its family, otherwise the backend's own name so two instances of one family stay distinguishable), the prompt `skill_prefix` (`$` for Codex, `/skill:` for Pi, `/` otherwise), `session_switcher` (whether the Claude session endpoints accept it), and `account_move` `{supported, preserves_conversation}` (true only for families with a tested conversation transfer: Claude and Codex). The create and update responses SHALL carry the same fields for the stored backend. The listing SHALL also include the reserved `dynamic` selector with `name` and `kind` equal to `dynamic`, `label` equal to `Dynamic`, and no command metadata. The `dynamic` selector SHALL NOT be creatable, updatable, or deletable as a command backend. Clients SHALL use these fields instead of hardcoding backend names.

#### Scenario: Backend list includes dynamic selector

- **WHEN** a client requests the backend list
- **THEN** the response includes the reserved dynamic selector without command metadata

#### Scenario: Second instance keeps its own label
- **WHEN** a backend named `claude-haiku` runs the `claude` command
- **THEN** its kind is `claude` and its label is `claude-haiku`

#### Scenario: Antigravity listed with metadata
- **WHEN** the backend roster contains `antigravity` with command `agy`
- **THEN** its entry has kind `antigravity`, label `Antigravity`, skill_prefix `/`, and session_switcher false

#### Scenario: Pi prefix follows the backend family

- **WHEN** the roster contains a custom-named backend that runs Pi
- **THEN** its `skill_prefix` is `/skill:`

### Requirement: Backend listing reports model policy

`GET /api/backends` SHALL include `model_policy` per backend: `configured` when the merged config defines `models`, `curated` when the family has a curated list, otherwise `freeform`. `models` and `model_policy` SHALL reflect the complete merged backend, including command overrides.

#### Scenario: Configured list reported
- **WHEN** `config.toml` defines `models` for a backend
- **THEN** its entry has `model_policy` `configured` and that list as `models`

### Requirement: Bridge event ingest endpoint
The REST API SHALL expose `POST /api/tasks/{id}/bridge/events`, authenticated like every `/api/*` route, accepting `{"events":[...]}` and recording them as the task's bridge state. It SHALL return 404 for an unknown task and 400 for a malformed body, and SHALL NOT alter any session or task state.

#### Scenario: Valid batch
- **WHEN** an authenticated client posts a valid batch for an existing task
- **THEN** the response is 200 with the count of accepted events and the task's bridge state reflects them

#### Scenario: Unknown task
- **WHEN** the task id does not exist
- **THEN** the response is 404

#### Scenario: Unauthenticated
- **WHEN** the request carries no valid token
- **THEN** the response is 401

### Requirement: Bridge state and shadow statistics endpoints
The REST API SHALL expose `GET /api/tasks/{id}/bridge` returning the task's latest bridge state (404 when none) and `GET /api/bridge/shadow` returning, per signal (`idle`, `needs_input`, `needs_input_permission`), the counters `agree`, `disagree`, `settling` and `no_bridge`, the settle window, and the currently open disagreements.

#### Scenario: Stats
- **WHEN** a client requests `GET /api/bridge/shadow`
- **THEN** the response lists the signals with their four counters

#### Scenario: Oversize body
- **WHEN** an event batch exceeds 1 MiB
- **THEN** the request is rejected as a bad request and nothing is recorded

### Requirement: Batched bridge authority snapshot

The authenticated GET /api/bridge/states endpoint SHALL return a task-id-keyed map of currently live, launch-matched Claude bridge states with uncertain permission needs-input corroborated against raw scraper input. Local daemon RPC and remote TUI SHALL read the same snapshot semantics. Existing task, Hera and status endpoints SHALL use these same resolved verdicts while preserving live bridge busy authority throughout permission intervals.

#### Scenario: Remote TUI reads bridge state

- **WHEN** the remote TUI refreshes its running tasks
- **THEN** it fetches a batched live snapshot and overrides terminal inference for authoritative bridge sessions

#### Scenario: No live bridge

- **WHEN** no current bridge is live
- **THEN** the batch endpoint returns an empty object and clients use scraping

### Requirement: Authenticated bridge delivery endpoints

The daemon SHALL expose POST /api/tasks/{id}/bridge/deliveries, /deliveries/authorize and /deliveries/ack under the existing authenticated task API. Pull and authorization SHALL require the current generation and boot; acknowledgment SHALL require its unguessable claim token. The daemon SHALL expose POST /api/tasks/{id}/bridge/budget for the coordinator Stop hook to enqueue an eligible nudge after its existing gates, returning enabled=false when the route is unavailable. Transport acknowledgment SHALL not mark durable mail read. These endpoints SHALL remain available to all frontends; web/macOS Bridge settings controls are a named follow-up.

#### Scenario: Disabled bridge delivery cannot authorize

- **WHEN** an authenticated mod requests authorization while bridge.delivery is false
- **THEN** the daemon returns authorized=false and the existing PTY path handles new deliveries

### Requirement: Bridge settings API round-trip

GET and PUT /api/settings SHALL expose a bridge section with enabled and delivery booleans. Partial updates SHALL leave absent keys unchanged and return effective configuration after the standard config.toml overlay. Remote TUI persistence SHALL use this section; web and macOS controls remain a named follow-up.

#### Scenario: Delivery-only update preserves master switch

- **WHEN** an authenticated client updates bridge.delivery alone
- **THEN** the API persists that value and returns the unchanged effective bridge.enabled value alongside it

### Requirement: Read-only bridge UI snapshot

GET /api/tasks/{id}/bridge/ui SHALL require existing API authentication and return effective UI settings, bridge liveness, bindings, role status, unread message summaries and context/coordinator budget. Each coordinator binding SHALL carry `workers` with the count of its orchestrator's active worker roles whose Hera status is working and blocked; cancelled planned nodes and roles with no status SHALL NOT count, and other binding kinds SHALL omit the field. Unknown tasks SHALL return 404. Reads SHALL never acknowledge or mark mail read, claim deliveries or mutate roles.

#### Scenario: Coordinator worker roll-up

- **WHEN** a coordinator's orchestrator has one working worker, two blocked workers, a done worker, a worker with no status and a cancelled planned node marked working
- **THEN** the coordinator binding's `workers` is `{"working": 1, "blocked": 2}` and a worker binding on the same task has no `workers` field

#### Scenario: Snapshot preserves mail

- **WHEN** an authenticated client repeatedly reads the snapshot
- **THEN** unread messages and pending deliveries remain unchanged

### Requirement: Bridge UI settings API

GET and PUT /api/settings SHALL include band and toasts booleans in the bridge section. Partial updates SHALL preserve omitted settings and return effective config.toml-over-DB values. Remote TUI SHALL map both keys through this contract.

#### Scenario: Band-only update

- **WHEN** a client updates bridge.band alone
- **THEN** the API persists it and returns unchanged effective delivery, enabled and toasts values

### Requirement: Move a task to another account over REST

`POST /api/tasks/{id}/account` with JSON `{"account": "<name>|default|auto", "force": <bool, optional>}` SHALL perform the account-move operation and resume the task's session as `POST /api/tasks/{id}/restart` does, responding 200 with `{from, to, resumed, started}`. An unknown task SHALL return 404; a live, non-idle session SHALL return 409 unless `force` is true, as SHALL a move or restart already in progress; every other rejection (unknown or unsupported target, same account, a backend whose `account_move.supported` is false, a Codex target that is not signed in or has no state database, no other candidate for `auto`) SHALL return 400 with the reason. The move SHALL serialize with other moves and restarts of the task and emit `task.account_changed` `{from,to,resumed,started}` once the account is persisted. A closed-out Hera worker with no live session SHALL get 409 `hera_closeout` unless `force_revive` is true. A restart failure SHALL return 500 `{"error":"restart failed","code":"restart_failed","account","moved","started":false,...}` with `moved:true` and the task left on the target. Kick errors, checked probe errors, and pending restarts at the response deadline SHALL instead report `restart_unknown`, `settings_applied:true`, `moved:true`, `rolled_back:false` and `started:false`. Accepted kicks SHALL use the runtime endpoint's checked restart probe; a confirmed dead replacement SHALL report `restart_failed`, and a confirmed live replacement SHALL report `started:true`. An ambiguous start SHALL preserve cleared Hera closeout state; a definite start failure SHALL restore it. The endpoint SHALL retain the resident gate and reject resident account moves without mutations.

#### Scenario: Move succeeds
- **WHEN** a client POSTs `{"account": "personal"}` for an idle task on `default`
- **THEN** the response is 200 with `from: "default"`, `to: "personal"`, and the task runs on `personal`

#### Scenario: Busy task
- **WHEN** the task's session is actively producing output
- **THEN** the response is 409 and nothing changes

### Requirement: Sandbox proposals are readable by any token and decidable only by the master token

The API SHALL serve `GET /api/sandbox/proposals` (optional `status` filter) and `GET /api/sandbox/proposals/{id}` to any authenticated token. `POST /api/sandbox/proposals/{id}/approve` (body: `scope` project|global, optional edited `paths`) and `POST /api/sandbox/proposals/{id}/reject` SHALL require the master token and return 403 otherwise. Deciding an already-decided proposal SHALL return 409.

#### Scenario: Device token cannot approve

- **WHEN** a device-token request POSTs approve
- **THEN** the response is 403 and the proposal remains pending

#### Scenario: argus_api_get can read status

- **WHEN** an agent reads `/api/sandbox/proposals` through `argus_api_get`
- **THEN** it receives the proposal list including each status

#### Scenario: Double approve

- **WHEN** the master token approves an already-approved proposal
- **THEN** the response is 409 and config is unchanged

### Requirement: Task context endpoint
`GET /api/tasks/{id}/context` SHALL return `{task_id, session_id, provider, live, measured_at, source, context}` where `context` is `{used_tokens, window_tokens, percent, categories}` and `categories` always lists `messages`, `memory`, `tools`, `agents`, `skills`, `system`, `compaction` with `null` for unmeasured values. It SHALL return 404 for a missing task and 200 with `live=false` and `context=null` for a task without a measurement or whose recorded measurement belongs to a replaced launch. The `live` flag SHALL reflect current process authority and bridge health, not measurement age. Unchanged context is deduplicated, so an old measurement with fresh heartbeats from the current launch SHALL remain `live=true`. Clients MAY use `measured_at` to display age. Replacing the session, process generation or account launch SHALL invalidate the old context. When the bridge is no longer live without a known replacement, recorded data SHALL return with `live=false`. It SHALL require authentication and expose aggregate counts only. After a live measurement the daemon SHALL emit `task.context_changed` with `{session_id, measured_at}` and no counts. For a Codex task the daemon SHALL read the recorded session's rollout (`provider` `openai`, `source` `codex_rollout`), report the latest `last_token_usage.total_tokens` (including compaction estimates) with `categories` all `null`, and leave window and percent `null` when no window was recorded. An absent, null, negative or malformed last total SHALL be unmeasured rather than manufactured zero. The read SHALL be bounded and read-only and SHALL NOT launch a Codex CLI or model turn. The daemon SHALL emit `task.context_changed` when a running reader-backed task's measurement time advances, with the same identity-only payload. Unpinned selection SHALL exclude subagents and reject conversations created before the current process launch. Rollouts SHALL be regular files in the task account's source-home or exact derived Argus overlay session storage and their session metadata SHALL match the selected session ID and worktree.

#### Scenario: Live measurement
- **WHEN** the current launch reports a measurement
- **THEN** GET returns `live=true` with its counts and one `task.context_changed` event was emitted

#### Scenario: Replaced session
- **WHEN** the running process's generation differs from the recorded measurement's
- **THEN** GET returns `live=false` and `context=null`

#### Scenario: Unchanged context remains live with fresh heartbeats
- **WHEN** a ten-minute-old context measurement belongs to the current launch and a fresh heartbeat arrives
- **THEN** GET returns `live=true` with the original counts and original `measured_at`

#### Scenario: Account replacement invalidates old context
- **WHEN** a task moves from account A to account B with a replacement process generation
- **THEN** GET hides A's context until B reports its own measurement, then returns B's session identity and category counts

#### Scenario: Codex measured context
- **WHEN** a Codex task's recorded rollout holds a token_count event with a window
- **THEN** GET returns `provider=openai`, `source=codex_rollout`, `used_tokens` from the last call, the window and a derived percent

#### Scenario: Codex session replaced or unmeasured
- **WHEN** the task's recorded session id has no thread in its worktree, or the rollout has no usable event
- **THEN** GET returns 200 with `context=null`

#### Scenario: Codex compaction estimate
- **WHEN** the latest last-token usage has zero input and output with `total_tokens=200000`
- **THEN** GET reports `used_tokens=200000`, matching Codex's context meter

Codex meter semantics are pinned to [upstream TokenUsage and TokenUsageInfo](https://github.com/openai/codex/blob/748ab55ca7de0b647d9a7a9d9a8e70e00f28666d/codex-rs/protocol/src/protocol.rs#L2493-L2625) and [context history](https://github.com/openai/codex/blob/748ab55ca7de0b647d9a7a9d9a8e70e00f28666d/codex-rs/core/src/context_manager/history.rs#L1143-L1158).

### Requirement: Bridge state carries the suggested next prompt
`GET /api/tasks/{id}/bridge` SHALL include `suggestion`, either `null` or `{text, session_id, generation, recorded_at}`. It SHALL be `null` when the provider offered none, the provider has no suggestion support, the suggestion was cleared or replaced, or the bridge is not live authority for the running launch. The existing 404 without bridge state SHALL be preserved. When the stored suggestion appears, changes or clears the daemon SHALL emit `task.suggestion_changed` with `{session_id, available, recorded_at}` and no text.

#### Scenario: Current suggestion
- **WHEN** the current launch reports a suggestion
- **THEN** GET returns it with session identity and timestamp and one `task.suggestion_changed` event with `available=true` was emitted

#### Scenario: Lost authority
- **WHEN** the running process's generation differs from the recorded one
- **THEN** GET returns `suggestion=null` with `live=false`

### Requirement: Read-only Hera message history

The system SHALL expose `GET /api/tasks/{id}/hera-messages` returning mail addressed to every role the task is or was bound to, paged by message id (`limit` 1-500 default 100, exclusive `before_id`), oldest first within a page, with `next_before_id`. It SHALL NOT mark messages read, alter delivery state or advance role tree cursors. Store failures SHALL return HTTP 500 with a generic error message; detailed diagnostics SHALL be logged on the server.

#### Scenario: History does not consume mail

- **WHEN** a client reads the history
- **THEN** no `read_at`, delivery state or unread count changes

#### Scenario: Invalid cursor

- **WHEN** `limit` or `before_id` is invalid
- **THEN** the response is 400

#### Scenario: History store failure

- **WHEN** task lookup or history retrieval fails because the store is unavailable
- **THEN** the response is 500 with `internal server error` and the store diagnostic appears only in server logs

### Requirement: Human board read-state and dismissal

The system SHALL expose `PUT /api/hera/roles/{role_id}/board/{item_id}/read-state` and `POST .../dismiss`, each requiring `expected_updated_at`, returning `{item, unread_count}`, and failing with coded errors `invalid_request`, `board_item_not_found`, `revision_conflict`, `item_resolved` or `board_write_failed`. Dismissal notes SHALL allow up to 64 KiB of decoded UTF-8 bytes, including JSON-escaped content, while the encoded request body remains bounded. A read-state conditional UPDATE that affects no row SHALL return the current missing, resolved or revision-conflicted error rather than success, and SHALL NOT emit a success event. REST and strict store mutations SHALL reject zero expected revision timestamps. Existing legacy resolution without an expected revision SHALL remain unchanged. Both REST handlers SHALL require exactly one JSON value and consume the bounded body through EOF before any mutation, including trailing whitespace in the encoded allowance.

#### Scenario: Stale revision

- **WHEN** the item changed since `expected_updated_at`
- **THEN** the response is 409 `revision_conflict` and the item stays unread and open

#### Scenario: Repeated dismissal

- **WHEN** an identical dismissal is repeated
- **THEN** the resolved item is returned and no second coordinator notice is written

#### Scenario: Escaped note at the limit

- **WHEN** a dismissal contains a valid note of at most 64 KiB decoded bytes, even when JSON escaping expands its encoded size
- **THEN** the dismissal succeeds and preserves the complete note

#### Scenario: Oversized dismissal

- **WHEN** the decoded note exceeds 64 KiB or the encoded request exceeds its bounded transport allowance
- **THEN** the response is 400 and the item remains unchanged

#### Scenario: Independent writer edits during acknowledgment

- **WHEN** another connection commits a revision change between read-state validation and its conditional UPDATE
- **THEN** the response is 409 `revision_conflict`, the edited item stays unread and no read-state success event is emitted

#### Scenario: Independent writer resolves or deletes during acknowledgment

- **WHEN** another connection resolves or deletes the item between read-state validation and its conditional UPDATE
- **THEN** the response is 409 `item_resolved` or 404 `board_item_not_found` respectively, with no successful item/count response or read-state event

#### Scenario: Zero expected revision

- **WHEN** either REST mutation or strict store mutation receives a zero expected revision timestamp
- **THEN** it fails as invalid input, REST returns 400 `invalid_request`, and the item, notices and events remain unchanged

#### Scenario: Trailing invalid input

- **WHEN** a valid board mutation object is followed by garbage or another JSON value
- **THEN** the response is 400 `invalid_request` and no item, notice or event is changed

#### Scenario: Trailing whitespace exceeds allowance

- **WHEN** trailing whitespace takes the entire encoded mutation body above its route's allowance
- **THEN** the response is 400 `invalid_request` before mutation, while whitespace within the allowance remains valid

### Requirement: Board change event

The system SHALL emit `hera.board_changed` after each committed board post, material edit, read-state change or resolution in the daemon process and after a board task's observable evidence changes, with payload `{role_id, item_id, unread_count, operation}` and no item bodies. Evidence-only changes SHALL use operation `task_evidence` and preserve authored `updated_at` and attention counts. Forwarding TUI-originated events across the process boundary to daemon SSE is deferred to ENG-1125; those writes remain durable and clients can refetch the roster for `board_unread`.

#### Scenario: Event follows commit

- **WHEN** a board mutation commits
- **THEN** one event is emitted with the updated unread count

#### Scenario: Reopening an acknowledged item

- **WHEN** a legacy reader acknowledges the same open board item more than once without an intervening unread transition
- **THEN** only the first unread to read transition emits an event

### Requirement: Recipient-indexed Hera history

History paging SHALL use a full recipient/message-id index covering both read and unread messages, with separate first-page and cursor queries so a cursor supplies a direct exclusive id range. Historical and current bindings SHALL retain the same message selection and ordering.

#### Scenario: History with unrelated read mail

- **WHEN** a task's ended and active roles have matching mail amid substantial unrelated read history
- **THEN** each page seeks the matching recipients, cursor pages also seek `id < before_id`, and returned IDs remain oldest first within the selected newest page

### Requirement: Targeted task pin action

The system SHALL expose `POST /api/tasks/{id}/pin` accepting `{"pinned":<bool>}` and returning 200 `{"task_id","pinned","archived"}` reflecting the stored flags. It SHALL write only the pinned and archived columns using SetPinned semantics (pinning clears archived; unpinning leaves archived alone) and SHALL NOT overwrite any other task field or start or stop a session. A request that changes nothing SHALL succeed without emitting `task.updated`. The endpoint SHALL return 400 for malformed JSON, a missing, null or non-boolean `pinned`, unknown fields, trailing non-whitespace, multiple JSON values, or a body over 1 KiB (including trailing whitespace); 404 for an unknown task; 500 for a store failure; and SHALL be open to any authenticated token.

#### Scenario: Pin preserves concurrent edits

- **WHEN** a task is renamed and its status changed, then pinned via the endpoint
- **THEN** the stored name and status are the newer values and only pinned changed

#### Scenario: Pin restores an archived task

- **WHEN** an archived task is pinned
- **THEN** the response has `pinned:true, archived:false` and the stored row matches

#### Scenario: Invalid body

- **WHEN** the body is `{"pinned":"yes"}` or `{}` or contains an unknown field
- **THEN** the response is 400 and nothing is stored or emitted

#### Scenario: Complete pin request validation

- **WHEN** a valid pin object is followed by garbage, another JSON value, or whitespace that takes the complete body above 1 KiB
- **THEN** the response is 400 and no task field or event is changed

#### Scenario: Pin body at the limit

- **WHEN** exactly one valid pin object and optional whitespace occupy at most 1 KiB through EOF
- **THEN** the request succeeds with the stored flags

### Requirement: Resize reports client-side keep-place state

`POST /api/tasks/{id}/resize` SHALL accept optional boolean `scrolled_up` and `composer_dirty` fields (absent means false) and SHALL return a `deferred` field: `"scrolled"`, `"draft"` or empty. When the resize would trigger the size-drift kill + resume, the daemon SHALL defer it when the composer holds unsent text (the Claude mod's report, else the rendered Claude composer read from the session's output tail when it is found, else `composer_dirty`) and otherwise when `scrolled_up` is true; the draft gate outranks the scroll gate. A deferral SHALL keep the task's cols cache invalidated so a later same-size resize re-evaluates, and SHALL be logged. `composer_dirty` alone SHALL stop holding after 10 minutes of deferrals at one width; the scroll gate is uncapped. The rendered-composer read SHALL run only while a kick is being evaluated. With `ui.rerender_keep_place` off both fields SHALL be ignored.

#### Scenario: Scrolled-up client

- **WHEN** a resize crosses the rerender margin with `scrolled_up` true and an empty composer
- **THEN** no kick is queued, the response carries `deferred: "scrolled"`, and a later same-size resize with `scrolled_up` false kicks

#### Scenario: Client flag only

- **WHEN** no mod report exists, the composer is not found on screen, and `composer_dirty` is true
- **THEN** the kick is deferred with `deferred: "draft"` until the flag clears or 10 minutes pass at that width

#### Scenario: Screen overrides a stale flag

- **WHEN** the rendered Claude composer is found empty and `composer_dirty` is true
- **THEN** the flag does not hold the kick

#### Scenario: Old client

- **WHEN** a resize omits both fields
- **THEN** behavior is unchanged from before this requirement

#### Scenario: Setting off

- **WHEN** `ui.rerender_keep_place` is off
- **THEN** both fields are ignored and no screen read occurs

#### Scenario: Steady state

- **WHEN** a resize does not cross the margin, or the cols are unchanged
- **THEN** the rendered-composer read does not run

### Requirement: Task usage endpoint
`GET /api/tasks/{id}/usage` SHALL return `{task_id, session_id, provider, measured_at, source, totals, turns, next_cursor}` where `totals` is `{input_tokens, cached_input_tokens, output_tokens}`, each turn is `{turn_id, input_tokens, cached_input_tokens, output_tokens}` listed newest first, and `input_tokens` includes `cached_input_tokens`. Counters SHALL be `null` when unreported and `0` only when measured zero. Omitting `session_id` SHALL select the task's current session even before its first measurement, returning that session ID with null totals and empty turns. A requested session not recorded for the task SHALL be 404, including for unsupported backends. `limit` defaults to 50 and is capped at 200; a non-positive or non-numeric `limit` or an invalid `before` cursor SHALL be 400. A task whose backend has no usage telemetry, or with no measurement yet, SHALL return 200 with `totals=null` and `turns=[]`. The endpoint SHALL require authentication, expose counts only, and never launch a CLI or model call. A reader failure SHALL NOT replace stored counters, and an older observation SHALL NOT overwrite a newer one. Sessions SHALL never be combined. Usage SHALL reuse the context reader's account storage, rollout metadata identity and uncaptured process launch checks. Identical observations SHALL make no row changes and turns outside retention SHALL NOT be reinserted. For a running task the daemon SHALL emit `task.usage_changed` with `{session_id, turn_id, measured_at}` and no counts after the stored observation advances, whether GET or the watcher ingests first. A new retained turn SHALL count as a change even when the session measurement timestamp is unchanged.

#### Scenario: Codex session and turns
- **WHEN** a Codex task's rollout holds two turns with token_count events
- **THEN** GET returns cumulative totals, both turns newest first, and re-reading changes nothing

#### Scenario: Replaced session
- **WHEN** the task's recorded session changes
- **THEN** the default GET reflects the new session only, with null totals and empty turns until measured, and `session_id=<old>` still returns the old session's own totals

#### Scenario: Unsupported provider
- **WHEN** the task's backend has no usage reader
- **THEN** GET returns 200 with `totals=null` and `turns=[]`

#### Scenario: GET ingests before watcher
- **WHEN** a GET ingests a changed observation before the next watcher tick
- **THEN** one usage change event is published and the unchanged watcher read does not duplicate it

#### Scenario: Uncaptured replacement launch
- **WHEN** a fresh live process has no captured session ID and only an older conversation is readable or stored
- **THEN** default GET returns null totals and empty turns without ingesting the older conversation

#### Scenario: Unpinned current session before measurement
- **WHEN** an unpinned task resolves and validates a newer main thread without a token measurement
- **THEN** default GET returns that thread ID with null totals and empty turns, whether stopped or live, without creating a measured usage row

### Requirement: Task failure projection

`GET /api/tasks` and `GET /api/tasks/{id}` SHALL include `failure`, `null` or `{"reason","source":"task_result","recorded_at"}`, derived from a Result object whose `failed` is boolean `true`. `recorded_at` SHALL be the persisted time the result last changed and SHALL be omitted when none was persisted. `reason` SHALL be bounded to 4 KiB. A malformed, non-object or unrelated Result SHALL yield `failure: null` and never an error. User stop, transport loss and nonzero exit SHALL NOT produce a failure. Standalone and Hera-bound tasks SHALL share the projection.

#### Scenario: Explicit failed result

- **WHEN** a task's Result is `{"failed":true,"reason":"validation failed"}`
- **THEN** its entry reports that reason, source `task_result` and the persisted `recorded_at`

#### Scenario: Malformed result

- **WHEN** a task's Result is not valid JSON
- **THEN** the request succeeds with `failure: null`

### Requirement: Stored pin state in task snapshots

Every task returned by `GET /api/tasks` and `GET /api/tasks/{id}` SHALL include a boolean `pinned` equal to the stored task's pin state. The field SHALL always be emitted, including false, so clients can distinguish an unpinned task from an older daemon that omits the field. Existing filters, routes and `task.updated` invalidation behavior SHALL remain unchanged.

#### Scenario: Pinned and unpinned task snapshots

- **WHEN** either task GET returns a pinned or unpinned task
- **THEN** its response explicitly contains `pinned:true` or `pinned:false` matching storage

#### Scenario: Snapshots after pin lifecycle mutations

- **WHEN** a task is pinned, unpinned, archived or restored by pinning
- **THEN** both task GETs reflect its stored pin state
- **AND** archiving clears the pin while pinning clears archived

### Requirement: Archived tasks reject REST input

The system SHALL load the task before writing any byte for `POST /api/tasks/{id}/input`. An unknown task SHALL return 404 `{"error":"task not found","code":"task_not_found"}`; an archived task SHALL return 409 `{"error":"task is archived","code":"task_archived"}` for both user and system `X-Input-Origin`, with zero bytes reaching the session and no change to needs-input state or input timestamps; a non-archived task with no session SHALL return 404 with code `no_active_session`; allowed input SHALL keep the raw body, 64 KiB limit and `{"status":"ok","bytes":"N"}` response. Input SHALL read the body before acquiring the per-task lock and SHALL check archive state while holding it. Archive, unarchive and input SHALL be serialized per task so that once an archive success is committed no later input reaches the session. A rejection SHALL emit no event and no log line SHALL contain input bytes.

#### Scenario: Archived live session

- **WHEN** a task with a live session is archived and input is posted with either origin
- **THEN** the response is 409 `task_archived` and the session's byte count and input timestamps are unchanged

#### Scenario: Concurrent archive and input

- **WHEN** inputs race an archive request
- **THEN** no input that begins after the archive response returns succeeds and no bytes are written after it

#### Scenario: Distinct failures

- **WHEN** the task is unknown, or live without a session, or live with a session
- **THEN** the responses are 404 `task_not_found`, 404 `no_active_session`, and 200 respectively

### Requirement: Cached provider usage is available to web Settings

The authenticated REST API SHALL expose current valid cached provider usage needed by web Settings: Claude five-hour and weekly windows for each configured Claude account, and the default Codex weekly reading. Each available window SHALL include its percentage and a reset timestamp when known. The endpoint SHALL read caches only; it SHALL NOT start provider probes or sign-in status lookups. Missing or expired windows SHALL be represented as unavailable.

#### Scenario: Provider snapshots are available

- **WHEN** web Settings requests usage and the daemon has valid provider snapshots
- **THEN** the response includes the percentages and known reset timestamps for each available window

#### Scenario: Valid depleted Codex reading has no reset time

- **WHEN** a valid cached Codex depleted reading has no reset timestamp
- **THEN** the response includes its percentage and omits the reset timestamp

#### Scenario: No current snapshot exists

- **WHEN** a provider cache is empty or its reading has expired
- **THEN** the response represents that provider window as unavailable

### Requirement: Tracked bulk task delete

The system SHALL expose `POST /api/tasks/bulk-delete` accepting `task_ids` (1 to 100 unique non-blank ids), an optional `idempotency_key` and `preconditions` (`allow_dirty`, `require_pr_closed`), and SHALL return 202 `{"job_id","status"}`, answering 400 for a malformed, empty, oversized, duplicate or blank selection. The complete request SHALL be a single JSON document within 64 KiB; malformed or oversized bodies SHALL return 400 `invalid_body`. Repeating a key with the same body SHALL return the same job; a different body SHALL return 409 `idempotency_conflict`. `GET /api/task-delete-jobs/{job_id}` SHALL return the job status, `completed`, `total` and per-task results (404 for an unknown job). Jobs SHALL be persisted, SHALL continue after the request disconnects, and SHALL be resumed after a daemon restart without repeating unsafe side effects. Per task the system SHALL skip missing tasks, live Hera coordinators (`hera_cascade_required`), dirty worktrees unless `allow_dirty`, and, when `require_pr_closed`, tasks whose cached PR state is not merged-closed, leaving them intact. It SHALL skip a Pending task with `task_creation_in_progress` only while its creation ownership fence is busy. Settled restart failures and returned ambiguous-start attempts remain eligible for deletion. It SHALL otherwise stop the session and confirm exit within a bounded deadline. When `allow_dirty` is false and the worktree exists, it SHALL check dirtiness at admission and again after confirmed session exit, under the task guard and repository ownership fence, before deleting any log, artifact, record or Git resource. A missing worktree MAY proceed; any other worktree stat error at either check SHALL be skipped with `dirty_check_failed`. A dirty post-exit worktree SHALL be skipped with `dirty_worktree`; a failed post-exit dirty check SHALL be skipped with `dirty_check_failed`. Both SHALL preserve the record and all resources with `record_deleted:false`; the stopped session remains resumable, and a persisted skipped result SHALL remain skipped on job recovery. After these checks it SHALL delete the record (emitting `task.deleted`) and remove the worktree and local and remote branches under the per-repo cleanup lock, touching only argus-managed worktrees and `argus/*` branches, and SHALL report a task `succeeded` only after git confirms each removal. The system SHALL emit `task_delete_job.updated` with `{"job_id","status","completed","total"}` on each progress change.

#### Scenario: Partial cleanup failure

- **WHEN** the branch of one selected task cannot be deleted
- **THEN** that task is `failed` with `record_deleted:true` and an error, and the other tasks are unaffected

#### Scenario: Protected tasks

- **WHEN** a selected task is a live coordinator, dirty, or lacks a closed PR under `require_pr_closed`
- **THEN** its result is `skipped` with the matching code and the task still exists

#### Scenario: Restart after record deletion

- **WHEN** the daemon restarts after a record was deleted but before cleanup finished
- **THEN** only the git cleanup is repeated, and it leaves any worktree or branch now owned by another task alone

#### Scenario: Session writes during stop

- **WHEN** a selected task passes the admission dirty check but becomes dirty during stop, or its post-exit dirty check fails, with `allow_dirty:false`
- **THEN** deletion skips the task with `dirty_worktree` or `dirty_check_failed`, preserves its record, logs, artifacts, worktree and branches, and recovery retains that skipped result

### Requirement: Task PR lifecycle projection

`GET /api/tasks` and `GET /api/tasks/{id}` SHALL include `pr_lifecycle` (`open|merged|closed|unknown`) from the cached `pr` namespace without invoking GitHub. A merged-closed `pr_state` with no verified terminal lifecycle (including a contradictory `open`), a missing PR, or any unrecognized value SHALL project `unknown`. `pr_state` semantics are unchanged.

#### Scenario: Closed and merged differ

- **WHEN** two tasks have `pr_state` `merged-closed` with lifecycles `closed` and `merged`
- **THEN** their entries report `pr_lifecycle` `closed` and `merged`

### Requirement: Task PR link endpoints

`GET /api/tasks/{id}/pr` SHALL return `{"source","url","state","lifecycle","checked_at"}` from stored state without invoking GitHub (`source` `manual|automatic`; `checked_at` RFC3339 or null). `PUT` with `{"url"}` SHALL accept only `https://github.com/<owner>/<repo>/pull/<n>`, canonicalize it, store it and return 200 with state and lifecycle `unknown` until verified; otherwise 400 with the association unchanged. `DELETE` SHALL clear the association and return 200 with `source` `automatic`; an absent link SHALL be a no-op preserving automatic cache without events. A linked cache with a different stored URL SHALL project the linked URL with unknown state/lifecycle and null checked_at until verified. A missing task SHALL be 404 and a store failure 500. All three require authentication.

#### Scenario: Invalid URL

- **WHEN** PUT supplies a non-github.com or non-pull URL
- **THEN** the response is 400 and the stored association is unchanged

### Requirement: Task runtime settings are editable with an explicit apply policy

`GET /api/tasks/{id}/runtime` SHALL return `task_id`, `runtime` (`backend`, `model`, `sandbox_override`, `prompt`), `live`, `busy`, `available_apply` and `revision`. `PATCH /api/tasks/{id}/runtime` SHALL accept optional `model`, `backend`, `sandbox_override`, `prompt`, required `apply` of `next_resume` or `restart`, optional `force` and `force_revive`, and a required `If-Match` revision. Responses: 400 for bad JSON, trailing data, a body over 256 KiB, a NUL-containing prompt, unknown backend, invalid override, invalid model, blank prompt, bad or missing `apply`, or no field; 403 for `sandbox_override` without the master token; 404 unknown task; 428 missing `If-Match`; 412 stale revision; 409 for `next_resume` on a live session, a busy restart without `force`, a pending restart, a backend family change with a saved session, an unresumable saved session, or an unforced Hera close-out. Every rejection SHALL leave all fields and the session untouched. On success the response SHALL carry `apply`, `changed_fields`, the new `revision`, the actual `session_id`, `live` and `started`. `restart` SHALL be a controlled stop, persist and resume, never an in-process switch. The If-Match check and runtime update SHALL compare the editable fields and session identity atomically. Conversation discovery SHALL NOT persist before admission; an admitted edit MAY commit the discovered session identity with the runtime columns. The bounded body SHALL be decoded before acquiring the cancellable task lock. If the restart fails after persisting, the response SHALL be 500 `{"error":"restart failed","code":"restart_failed","settings_applied","started":false,"live","rolled_back","revision"}` stating what actually happened; A kick error, failed outcome probe, or a restart still pending at the response deadline SHALL return 500 with code `restart_unknown`, `settings_applied:true`, `rolled_back:false` and `started:false`, retaining the candidate settings because the replacement may still start. A completed kick with no live session SHALL return `restart_failed` with `started:false`. An ambiguous session start SHALL preserve the cleared Hera close-out state because the session may still start. The resident row SHALL be hidden from GET with 404 and rejected by PATCH with 409 through the existing resident gate and error shape, without runtime writes or session changes.

#### Scenario: Next-resume edit

- **WHEN** a stopped task's model is patched with `apply=next_resume`
- **THEN** only the runtime columns change and `task.runtime_changed` carries `started:false` and no prompt text

#### Scenario: Stale revision

- **WHEN** `If-Match` does not equal the current revision
- **THEN** the response is 412 and nothing changes

#### Scenario: Restart fails after persist

- **WHEN** a restart cannot start the session after settings were stored
- **THEN** the response is 500 with `settings_applied:true`, `started:false`

### Requirement: task.runtime_changed event

The daemon SHALL emit `task.runtime_changed` with payload `{"apply","changed_fields","started"}` once a runtime PATCH that persisted settles, and SHALL NOT emit it for rejections or a rolled-back restart. `task.updated` SHALL list `runtime` when `sandbox_override` changes.

Client runtime controls remain named follow-ups for web (ENG-1076), TUI (ENG-1091), and macOS runtime controls: named follow-up, ticket to be filed.

#### Scenario: Persisted runtime patch settles

- **WHEN** a runtime PATCH persists and settles
- **THEN** the daemon emits one `task.runtime_changed` event with `apply`, `changed_fields` and `started`
- **AND** rejected or rolled-back restarts emit no such event

### Requirement: Account management endpoints

The server SHALL let the master token create, edit and delete database-owned accounts, and SHALL report each account's field source and editability.

#### Scenario: Create

- **WHEN** the master token POSTs a valid new account
- **THEN** the response is 201 with the effective account, the row is stored and `config.changed` `{"resource":"accounts","name":"<name>"}` is emitted

#### Scenario: Non-master write

- **WHEN** a device token POSTs, PATCHes or DELETEs an account
- **THEN** the response is 403 and nothing is stored

#### Scenario: Invalid or reserved input

- **WHEN** the name or a directory is invalid, the name is `default`, or a directory is shared with another account
- **THEN** the response is 400 and nothing is stored

#### Scenario: config.toml ownership

- **WHEN** an account is defined in config.toml
- **THEN** its `source` fields are `config_file`, `editable` is false, and PATCH or DELETE return 409

#### Scenario: Delete while referenced

- **WHEN** a task (including resident and archived rows), default, project or artifact-home mapping, configured resident account or routing tier names the account
- **THEN** DELETE returns 409 with a `references` body and the account is kept. An incomplete reference read returns 500 and leaves the account unchanged

#### Scenario: Concurrent field edits

- **WHEN** Settings and REST edit different fields of the same account
- **THEN** each edit is merged with the current stored row and validated atomically, preserving compatible changes
- **AND** an edit that would leave both credential directories empty changes nothing and returns HTTP 400 from REST or an inline validation error from Settings

### Requirement: Account default endpoints

The server SHALL expose the global and per-project account defaults and let any authenticated token change them unless config.toml owns the selection.

#### Scenario: Distinguishable values

- **WHEN** a client GETs `/api/account-defaults`
- **THEN** each entry carries `explicit` (null when unset), `effective`, `source` and `editable`

#### Scenario: Set and clear

- **WHEN** a client PUTs `{"account":"work"}` then `{"account":null}`
- **THEN** the stored selection is set then removed, other projects' mappings are untouched, and `config.changed` is emitted each time

#### Scenario: Rejections

- **WHEN** the account property is missing or the account is unknown
- **THEN** the response is 400; an unknown project is 404; a config.toml-owned selection is 409; nothing is stored

#### Scenario: Existing tasks

- **WHEN** a default changes
- **THEN** tasks already bound to an account keep it

### Requirement: Explicit schedule model is validated before saving

REST and MCP schedule creation and update SHALL validate a non-empty explicit model against the fresh merged backend selected by the same explicit, project, routing and default precedence used at task creation. Resolution at save time SHALL NOT reserve a launch. REST SHALL return the structured 422 model_not_allowed response used for task creation; MCP SHALL return a tool error identifying the rejected model and backend. A rejected save SHALL leave the stored schedule and run bookkeeping unchanged. Empty models SHALL pass. Validation at fire time SHALL remain in CreateAndStart because backend configuration and routing may change after saving. Existing LastRunAt and one-shot retry semantics SHALL remain unchanged.

#### Scenario: Invalid recurring or one-shot model is rejected on save

- **WHEN** a schedule is created or updated with a model outside its resolved backend policy
- **THEN** the save fails without inserting or changing a schedule

#### Scenario: Allowed model is saved

- **WHEN** a schedule carries a model permitted by its resolved backend
- **THEN** the model is saved and existing run bookkeeping is preserved

### Requirement: Base-aware git status and diff

`GET /api/tasks/{id}/git/status` and `GET /api/tasks/{id}/git/diff?path=` SHALL compare against the task's `base_branch` when set and include a `comparison` object in the response. Existing fields keep their shapes. A cold status collection failure or a diff collection failure SHALL return 500 rather than an empty result. A warm status collection failure SHALL serve HTTP 200 with the last cached snapshot marked `stale=true`.

#### Scenario: Comparison metadata
- **WHEN** a stacked task's status is requested
- **THEN** the response includes `comparison.requested_base` equal to the task's base

#### Scenario: Git failure
- **WHEN** a cold status request or diff request targets a worktree that is not a git repository
- **THEN** the response is 500
#### Scenario: Warm collection failure
- **WHEN** a status refresh fails after a successful cached snapshot exists
- **THEN** status returns 200 with that snapshot and `stale=true`

### Requirement: Project REST endpoints expose and preserve the diligence profile

`GET /api/projects/full`, `POST /api/projects` and `PUT /api/projects/{name}` SHALL return each project's `profile` (empty string for the default binding). `POST` SHALL accept `profile`. `PUT` SHALL preserve the stored profile when `profile` is omitted, clear it when `""`, and set it when a name. An unknown nonempty profile or blank path SHALL return 400, an unknown project on `PUT` 404, a project defined in config.toml 409, and a store failure 500. After a committed change the daemon SHALL emit `config.changed` with payload `{"resource":"projects","name":<name>}` and no task id; a no-op save SHALL emit nothing.

#### Scenario: Unrelated edit keeps the profile

- **WHEN** a project with profile `lean` is saved with only a new path and backend
- **THEN** the stored profile is still `lean` and the response says so

#### Scenario: Explicit clear

- **WHEN** `PUT` carries `"profile":""`
- **THEN** the stored profile is empty

#### Scenario: Unrelated save overlaps an explicit profile change

- **WHEN** a PUT omits profile and another writer commits an explicit profile change before that PUT writes
- **THEN** the PUT preserves the current profile atomically and emits config.changed only if its own committed row changes

#### Scenario: Identical POST

- **WHEN** POST saves an existing project with identical values
- **THEN** it returns the project without emitting config.changed

#### Scenario: File-only project ownership

- **WHEN** PUT targets a project defined only in config.toml
- **THEN** it returns 409 without creating a database project

### Requirement: Settings expose the configured spinner style

`GET /api/settings` SHALL include `display.spinner_style`, and `PUT /api/settings` SHALL accept an optional `display.spinner_style` of `progress`, `dots`, `braille` or `classic`, persisted to the same setting the TUI reads. A missing `display` SHALL leave it unchanged. An unknown value SHALL return 400 `{"error":"invalid spinner style","code":"invalid_spinner_style"}` with nothing written. A valid update SHALL return 200 with the full settings response.

#### Scenario: Round trip

- **WHEN** a client PUTs `display.spinner_style` `braille`
- **THEN** the response and the next GET report `braille` and the TUI config reads `braille`

### Requirement: Stream clipboard events preserve presence

On `/api/tasks/{id}/stream`, the `clipboard` event SHALL be `{"text":""}` for a staged empty value, `{"text":"…"}` for text, and `{"cleared":true}` only for clear or expiry. The connect snapshot and live events SHALL use the same semantics.

#### Scenario: Snapshot and live agree

- **WHEN** an empty value is staged before and after the stream connects
- **THEN** both events are `{"text":""}`

### Requirement: Reveal a contained task path on the daemon host

`POST /api/tasks/{id}/reveal` with JSON `{"path": "<relative>"}` or `{}` SHALL require the master token and open the task's worktree directory (`open -a Finder <dir>`, `"target":"worktree"`) when no path is given, or reveal one regular file (`open -R <file>`, `"target":"file"`) otherwise, responding 200 `{"status":"opened","target":...,"host":"daemon"}` only after the launcher returns success. The command SHALL run with an argument vector, never a shell, and clients cannot choose the application or command. The body SHALL contain one JSON value followed only by whitespace (an empty body is also allowed). Worktree mode SHALL require a real directory at the stored path, checked with Lstat; a final symlink or non-directory SHALL return 400 `invalid_path` without launching. Finder SHALL be selected explicitly so a post-check replacement cannot activate another application. Immediately before launch the server SHALL resolve symlinks and require the resolved path to stay inside the resolved worktree; absolute paths, `..` segments, NUL bytes, any `.git` segment (before or after resolution, case-insensitive), symlink escapes, and non-regular files SHALL return 400 `invalid_path` without launching. An unknown task or a task with no worktree SHALL return 404 `task_not_found`; a missing worktree or path 404 `path_not_found`; a non-darwin host 501 `unsupported_host`; a launcher failure 500 `reveal_failed`. No SSE event is emitted.

#### Scenario: File with spaces
- **WHEN** a master client reveals `sub/my file.txt`
- **THEN** the launcher receives `open`, `-R`, and the resolved path as exactly one argument

#### Scenario: Symlink escape
- **WHEN** the path resolves outside the worktree
- **THEN** the response is 400 `invalid_path` and the launcher is not invoked

#### Scenario: Device token
- **WHEN** a device token calls the route
- **THEN** the response is 403 and nothing launches

### Requirement: Daemon runtime identity and restart-only control

`GET /api/runtime` SHALL serve to any authenticated token `{boot_id, daemon{hash,booted_at,state}, installed{hash}, supervisor{hash,state,compatibility}, restart_supported}`. `boot_id` is opaque and unique per daemon process. `state` is `current`, `stale` or `unknown` and compares content hashes against the installed executable; supervisor `compatibility` (`compatible`, `incompatible`, `unknown`) comes from the executed-surface verdict and is independent of hash equality. A missing installed executable, an unreachable supervisor or a failed BootInfo yields a null hash and `unknown`, never stale. Clients cannot supply executable paths.

`POST /api/daemon/restart` with `{"expected_boot_id": "..."}` SHALL require the master token and replace only the daemon with the already-installed binary: no build, no file replacement, no supervisor restart. It SHALL return 400 for a malformed or missing body, 403 for a non-master token, 503 when `restart_supported` is false (supervisor mode off, since agents would not survive), 409 when `expected_boot_id` differs from the current boot or a restart is already pending, 500 if acceptance fails, and otherwise 202 `{"restart_requested":true,"boot_id":"<current>"}` flushed before the successor is launched. The body SHALL contain exactly one JSON value followed only by whitespace. A failed launch or a successor exit before takeover SHALL clear the pending latch so a retry can proceed; while the successor is starting, the latch SHALL remain held. Completion is observed by reconnecting and reading a different `boot_id`; a retry against the successor conflicts.

#### Scenario: Concurrent requests
- **WHEN** several restart requests with the current boot id arrive together
- **THEN** exactly one is accepted and the successor is launched once

#### Scenario: Legacy in-process mode
- **WHEN** the daemon owns the agent PTYs itself
- **THEN** restart returns 503 and no process is signalled

#### Scenario: Stale boot id
- **WHEN** the client sends a boot id from before a restart
- **THEN** the response is 409 and nothing restarts

#### Scenario: Successor exits before takeover
- **WHEN** the accepted successor execs successfully but exits before replacing the serving daemon
- **THEN** the original daemon permits a later restart request instead of returning restart_pending forever

### Requirement: Revisioned git status

`GET /api/tasks/{id}/git/status` SHALL include `git_revision`, `stale` and `watch_degraded`. `watch_degraded=true` indicates watcher allocation failed or exceeded a resource budget and reconciliation uses max-age refreshes. Archived tasks SHALL be served uncached and unwatched. A cold read SHALL await one bounded refresh and return 503 `{"error","code":"git_status_unavailable"}` on timeout. Cold collection failures return 500; warm collection failures retain HTTP 200 with stale cached data. Existing 404 and authentication behavior is unchanged.

#### Scenario: Cached read
- **WHEN** status is requested twice with no change
- **THEN** both responses carry the same `git_revision` and `stale=false`

#### Scenario: Cold timeout
- **WHEN** the first refresh exceeds the bound
- **THEN** the response is 503 with code `git_status_unavailable`
#### Scenario: Slow watcher setup
- **WHEN** watcher traversal is slow
- **THEN** it runs off the request path and does not delay the bounded cold status response

#### Scenario: Resource fallback
- **WHEN** watcher allocation fails or a budget is exceeded
- **THEN** the whole partial watcher is closed and later status responses expose `watch_degraded=true`

### Requirement: Discard one task file

`POST /api/tasks/{id}/git/discard` SHALL accept `{path, scope, delete_untracked}` (scope `local` only) and return 200 `{path, discarded:true, scope}`. Invalid paths return 400 `invalid_path`; unknown task or worktree 404; untracked without the flag, renames, conflicts and clean paths 409; git failures 500, each as `{"error","code"}`. Archived tasks return 409 `task_archived`. Discard and archive SHALL share the per-task lock, and discard SHALL re-read task state under that lock. No event is emitted on failure.

#### Scenario: Untracked requires flag
- **WHEN** an untracked file is discarded without `delete_untracked`
- **THEN** the response is 409 `untracked_requires_delete` and the file remains
#### Scenario: Archive fences discard
- **WHEN** discard arrives after archive or waits behind an archive mutation
- **THEN** it returns 409 `task_archived` without changing file or index contents

### Requirement: Git status file counts

`GET /api/tasks/{id}/git/status` SHALL include `files` from the same snapshot and comparison base as the legacy `Status`, `Diff`, `BranchDiff` and `BranchFiles` fields, which remain populated. Cold status collection failures return 500; a failed refresh with a cached snapshot returns the prior snapshot with 200 and `stale=true`. Cold reads that exhaust the bounded wait return 503.

#### Scenario: Files alongside legacy fields
- **WHEN** a worktree has a modified file
- **THEN** the response has `Status` text and a `files` entry with its counts

### Requirement: Board decision launch link

`POST /api/hera/roles/{role_id}/board/decision-link` SHALL require a master or device token and return `{"url":"/decide#ticket=<opaque>&board=<board_id>[&item=<item_id>]"}` for an eligible coordinator. The optional `focus_item_id` body field SHALL select an item on that board, including a finished item. The Takk ticket SHALL be short-lived and single-use. The board and item fragment fields SHALL select initial focus. Unknown coordinators SHALL return 404 `board_item_not_found`, non-coordinators SHALL return 400 `invalid_request` and hidden, archived or nuked roles SHALL be refused. Empty boards SHALL be valid launch targets. The link SHALL be returned with `Cache-Control: no-store`, and the ticket SHALL stay out of logs.

#### Scenario: TUI preselection

- **WHEN** a master/device client launches an empty visible coordinator role
- **THEN** it receives a Takk launch URL that selects the coordinator's board and scopes access to boards visible on the rail

#### Scenario: Invalid target

- **WHEN** the target is unknown, non-coordinator or not visible under rail rules
- **THEN** launch is rejected with no ticket or unauthorized board access

### Requirement: Board decisions read endpoint

The REST API SHALL expose `GET /api/hera/roles/{role_id}/board/decisions`, accepting a master or device token for an eligible coordinator role, returning `{"role_id":N,"coordinator":"<name>","items":[…]}` where `items` are the role's open `decision` items in ascending id order. Each item SHALL carry `id`, `subject`, `body`, `updated_at`, `structured` (null for a plain item) and `read`. The endpoint SHALL NOT mark items read and SHALL NOT include `fyi` or resolved items.

#### Scenario: Round contents

- **WHEN** a board has two structured decisions, one plain decision, one fyi and one resolved decision
- **THEN** the response lists the three open decisions in id order and omits the fyi and the resolved item

#### Scenario: Read state untouched

- **WHEN** the endpoint is called
- **THEN** no item's read state or `updated_at` changes

### Requirement: Board answers endpoint

The REST API SHALL expose `POST /api/hera/roles/{role_id}/board/answers`, accepting a master or device token for an eligible coordinator role, with body `{"answers":[{"item_id":N,"expected_updated_at":"<RFC3339>","choice":"<option id>|other","note":"<text>"}]}`. The body SHALL contain exactly one JSON value, at most 16 answers, notes of at most 4 KiB, a nonzero `expected_updated_at` per answer, and SHALL be consumed through EOF before any mutation. The endpoint SHALL return 200 with `{"results":[{"item_id":N,"outcome":"<outcome>","item":{…}}],"unread_count":N}` where each outcome is one of `resolved`, `conflict`, `already_resolved`, `not_found` or `invalid`, and `item` is the current item for `conflict` outcomes. A malformed body SHALL return 400 `invalid_request`. All `resolved` items and the single summary message described in `board-decision-page` SHALL commit in one transaction; non-`resolved` outcomes SHALL change nothing and SHALL NOT prevent other answers in the same request from resolving. A `hera.board_changed` event SHALL be emitted once per resolved item after commit.

The answer payload SHALL additionally accept action (answer/comment; omitted means answer), action_id and annotations. Every annotation SHALL carry a unique annotation_id, type (COMMENT or DELETION), source-field start/end paths and UTF-16 rendered-text offsets, selected-text hash and prefix/suffix context bounded to 64 Unicode code points per boundary, plus optional comment; the server SHALL derive and persist its quote from the expected revision. Annotation-bearing answers and all comments SHALL require a valid unique action ID under the existing FYI ID grammar. Comment SHALL require empty choice and at least a non-whitespace note or annotation; it SHALL return commented without resolving. Answers SHALL retain choice and required-note validation. COMMENT annotations SHALL require non-whitespace comment text at most 4096 UTF-8 bytes; DELETION SHALL allow an empty comment with the same maximum when supplied. At most 20 annotations of all types combined SHALL be accepted per item; quote text SHALL be capped at 512 UTF-8 bytes. Unknown/excluded or out-of-bounds ranges, mismatched hashes/context, duplicate annotation IDs or unsupported types/replacement fields SHALL be invalid. Overlapping and identical ranges with distinct IDs SHALL be valid; no source edit SHALL be applied. Oversized fields, duplicate action/item IDs, trailing JSON and invalid envelopes SHALL return 400 before mutation. The bounded decoder SHALL accommodate sixteen maximum-size annotated actions including JSON escaping. Receipt replay SHALL precede staleness/closed checks; payload mismatch SHALL be invalid. New annotations on closed decisions SHALL return invalid, never already_resolved as a feedback success. Unannotated ordinary answers retain existing behavior. All successful results (including commented) and their single summary SHALL follow the durable coordinator-board contract. Only newly resolved items SHALL emit board_changed events. Logs SHALL contain IDs/counts/outcomes, never annotations or quotes.
#### Scenario: Mixed annotated outcomes

- **WHEN** one annotated answer resolves, one decision comment succeeds and another conflicts
- **THEN** the batch returns resolved, commented and conflict, commits one existing summary for successful actions and leaves the comment-only decision open

#### Scenario: Invalid anchors and limits

- **WHEN** an action names an excluded heading range, repeats an annotation ID, exceeds 20 annotations or has an oversized multibyte comment
- **THEN** invalid ranges/IDs/types yield per-action invalid and envelope limit violations return 400 before mutation

#### Scenario: Payload collision

- **WHEN** a committed decision action ID is reused with changed annotations
- **THEN** invalid is returned without changing the original receipt or duplicating feedback

#### Scenario: Mixed outcomes

- **WHEN** a request answers one current item, one item the coordinator edited after load, and one already-resolved item
- **THEN** the response reports `resolved`, `conflict` (with the current item) and `already_resolved`, only the first item changes, and one summary message exists

#### Scenario: Nothing resolved

- **WHEN** every answer returns a non-`resolved` outcome
- **THEN** no item changes and no message is written

#### Scenario: Trailing garbage

- **WHEN** a valid body is followed by another JSON value
- **THEN** the response is 400 `invalid_request` and nothing changes

#### Scenario: Oversized round

- **WHEN** a request carries 17 answers or a note over 4 KiB
- **THEN** the response is 400 `invalid_request` and nothing changes

### Requirement: Board item JSON carries structured data and resolution choice

Board item JSON returned by `GET /api/hera/roles/{id}/board` and the new decision endpoints SHALL include `structured` (an object with `options`, `recommended` and `reason`, or null for a plain item) and `resolution_choice` (the chosen option id, `other`, or empty). These fields SHALL be additive; existing fields and their semantics SHALL be unchanged.

#### Scenario: Resolved structured item

- **WHEN** a structured item was answered with option `auto-retry`
- **THEN** the board JSON for that item carries `resolution_choice: "auto-retry"`, `resolved: true` and `resolved_by: "human"`

#### Scenario: Legacy item

- **WHEN** an item was posted before this change
- **THEN** its JSON carries `structured: null` and `resolution_choice: ""`

### Requirement: Authenticated aggregate decision launch

`POST /api/hera/board/decision-link` SHALL require a master or device token, reject other authenticated token classes with 403 and unauthenticated requests with 401, and return `{"url":"/decide#ticket=<opaque>"}`. The endpoint SHALL accept an empty body or one empty JSON object and reject malformed or trailing JSON with 400 before minting. Argus SHALL compute the allowed boards from the canonical rail-visibility rules and Takk SHALL issue the scoped, short-lived, single-use ticket. The URL SHALL be same-origin relative and returned with `Cache-Control: no-store`. The role-specific launch endpoint SHALL use the same ticket contract and add the requested board as preselection.

#### Scenario: Phone launch without the TUI

- **WHEN** a device-authenticated PWA requests an aggregate launch
- **THEN** it receives a URL whose fragment ticket is exchangeable for the scoped Takk browser session without any TUI action

#### Scenario: No eligible coordinators

- **WHEN** the eligible role set is empty
- **THEN** launch returns 409 `no_boards` and issues no ticket

#### Scenario: Scoped credential rejected

- **WHEN** an Argus plugin scope token tries to mint an aggregate ticket
- **THEN** it receives 403 and no ticket exists

### Requirement: Aggregate open board counts

`GET /api/hera/board/decision-counts` SHALL require master/device authentication and return kind counts `decisions`, `fyis`, `actions`, `todos` and `tasks`, plus `ready_actions`, `total` and `roles` with per-role counts for the same canonical rail visibility/order policy as navigation, including visible empty and nested coordinators. Counts SHALL include open items regardless of read state, exclude resolved and human-deferred items and leave read state and timestamps unchanged. The Tasks count SHALL include coordinator-deferred work. The Decide CTA `total` SHALL sum decisions, FYIs and ready actions. Totals and per-role counts SHALL come from one consistent read snapshot. The Takk browser cookie SHALL grant no access to this endpoint.

#### Scenario: Count both kinds

- **WHEN** eligible boards contain two unread decisions, a read FYI and a resolved FYI and a coordinator-deferred task
- **THEN** counts are decisions 2, FYIs 1, Tasks 1 and total 3 without mutating board state

### Requirement: Mixed decision page item reads

`GET /api/hera/roles/{role_id}/board/decide-items` SHALL require a master or device token and an eligible coordinator. It SHALL return role ID, orchestrator and coordinator names, per-kind counts and `items` from a consistent snapshot, with all open board kinds in board order and human-deferred items excluded by default. Each item SHALL include existing decision fields plus `kind`; FYIs SHALL have null structured data. Task rows SHALL carry the shared task object. The decision-navigation response SHALL include the per-role open `tasks` count, including coordinator-deferred stories. The endpoint SHALL NOT mark items read or change timestamps. Existing `/board/decisions` SHALL retain its decision-only filter and response shape.

#### Scenario: Mixed read

- **WHEN** an eligible board has a decision, an FYI, an open Task and a resolved item
- **THEN** decide-items returns the three open items with kind and counts while decisions returns only the open decision

#### Scenario: Wrong role

- **WHEN** a master/device client requests decide-items for a role hidden under canonical rail rules
- **THEN** it receives 403 and no board data

### Requirement: Retry-safe FYI actions endpoint

`POST /api/hera/roles/{role_id}/board/fyi-actions` SHALL require a master or device token and a currently rail-visible coordinator. The body SHALL be `{"actions":[{"action_id":"<opaque client ID>","item_id":N,"expected_updated_at":"<RFC3339>","action":"comment|dismiss|comment_and_dismiss|done|dropped|start","note":"…"}]}` with one to sixteen actions. Each action ID SHALL be 1–128 ASCII letters, digits, hyphens or underscores, unique within the request; item IDs SHALL also be unique within the request. Timestamps SHALL be nonzero, notes SHALL be at most 4 KiB UTF-8 and comment actions SHALL require non-whitespace notes; dismiss SHALL require an empty note. Invalid envelope, duplicate IDs/items, oversized notes or trailing JSON SHALL return 400 `invalid_request` before any mutation. An unsupported action or empty required comment SHALL yield a per-action invalid result. The whole body SHALL be consumed through EOF before mutation.

The response SHALL be `{"results":[{"action_id":"…","item_id":N,"outcome":"commented|started|resolved|already_resolved|conflict|not_found|invalid","item":{…}}],"unread_count":N}`; conflict SHALL include current item content. Missing items, items owned by another board, and decision items SHALL return not_found without leaking content; resident approvals SHALL be invalid. Current revision mismatch SHALL return conflict. Already-resolved FYIs SHALL return already_resolved for dismiss/comment_and_dismiss without storing a new comment or notice; comment-only SHALL return invalid because feedback was not delivered. Successful receipt replay SHALL precede these item-state checks and return the original result. Successful outcomes SHALL obey the coordinator-board durable FYI contract; other outcomes SHALL not mutate or block unrelated successful actions. All successful receipts, resolutions and at most one FYI summary SHALL commit atomically per request. After commit, each newly resolved or started item SHALL emit one `hera.board_changed` event; comment-only SHALL not pretend the item changed revision. Decision answers SHALL retain their existing endpoint, payload and summary semantics.

Actions SHALL additionally accept annotations using the same revision-bound range/type/ID validation, 20-per-item maximum, 4096 UTF-8 byte comment cap and 512-byte server-derived quote cap as decision responses. Comment/comment_and_dismiss SHALL require a non-whitespace note or at least one annotation; dismiss SHALL require both empty note and no annotations. Existing durable fingerprint/replay semantics SHALL include full annotations. New feedback-bearing actions targeting closed FYIs SHALL be invalid, including comment_and_dismiss with annotations; only replay may confirm earlier delivered feedback. Request decoding SHALL remain bounded while accommodating sixteen maximal annotated actions and JSON escaping. Decision answers now support annotation-bearing answers and comment actions as specified by Board answers endpoint.
The batch SHALL also accept `done` for actions and unstarted todos and `dropped` or `start` for unstarted todos, without choice or annotations. A successful start SHALL return `started` with the item and its `started_at`, keep it open, and write the coordinator notice in the same transaction as the receipt. New start requests cannot mutate a started or resolved todo. All these operations use the same revision and receipt rules.

#### Scenario: FYI annotation without general note

- **WHEN** a valid Comment action has annotations and empty note
- **THEN** commented is returned with full annotations durably stored and no item resolution

#### Scenario: Dismiss cannot swallow annotations

- **WHEN** dismiss carries an annotation
- **THEN** invalid is returned without dropping or delivering that feedback

#### Scenario: Mixed action batch

- **WHEN** one FYI receives a comment, another is dismissed and a third conflicts
- **THEN** results are commented, resolved and conflict, with one comment notice, no dismissal notice and no change to the conflicted item

#### Scenario: Replay after restart

- **WHEN** an authenticated native client retries an identical committed action ID after daemon restart
- **THEN** it receives the stored outcome and no duplicate comment, resolution event or notice

#### Scenario: ID reused with changed payload

- **WHEN** a committed action ID is reused with a different item, revision, action or note
- **THEN** that action is invalid and the original receipt/comment remains unchanged

#### Scenario: Closed FYI

- **WHEN** an FYI is resolved elsewhere before a new comment-only action arrives
- **THEN** the result is invalid and no comment/notice is recorded

#### Scenario: Invalid envelope

- **WHEN** a request contains seventeen actions, duplicate item IDs, an oversized note or trailing JSON
- **THEN** it returns 400 before any receipt, item change or notice is committed

#### Scenario: Start leaves the todo in the open snapshot

- **WHEN** an authenticated native client successfully submits a todo start
- **THEN** the response contains a started receipt and Decide items still lists the todo with its start timestamp

### Requirement: Scoped decision navigation metadata

GET /api/hera/board/decision-navigation SHALL require a master or device token and return `{roles:[{role_id,parent_role_id,orchestrator,coordinator,decisions,fyis}]}` from a consistent snapshot. Rows SHALL be exactly the canonical Hera rail-visible coordinator projection in depth-first rail order, excluding hidden/archived/nuked branches and workers, including nested sub-coordinators and empty or unbound visible coordinators. parent_role_id SHALL reference the canonical visible coordinator parent or null. Counts SHALL include open items regardless of read state; reads SHALL not mutate item state. The endpoint SHALL share visibility/order policy with the TUI rather than inventing a name/ID sort. It SHALL expose no task/session bodies or broad roster details. Kanban section headings and collapse controls are omitted while their ordering is preserved.

#### Scenario: Canonical tree and counts

- **WHEN** the rail includes a parent, its sub-coordinator, an empty coordinator, plain workers and hidden/archived branches
- **THEN** metadata contains only the visible coordinator rows in rail order with canonical parent IDs and accurate kind counts, including the empty row

#### Scenario: Takk cookie grants no Argus access

- **WHEN** a browser presents only a Takk review cookie to decision navigation or the general Hera roster
- **THEN** both requests are denied without board or roster data

### Requirement: Project rename

`PUT /api/projects/{name}` SHALL accept an optional `new_name`. When present and
different from `{name}`, the daemon SHALL atomically rename the project and
rewrite all stored references to it.

#### Scenario: Rename succeeds
- **WHEN** a DB-defined project `alpha` has tasks and a per-project account and `new_name` is `beta`
- **THEN** the project, its tasks, schedules, hera roles and account mapping all reference `beta` and none reference `alpha`

#### Scenario: Target name exists
- **WHEN** `new_name` names another existing project
- **THEN** the response is 409 and nothing changes

#### Scenario: Defined in config.toml
- **WHEN** the project is defined in `config.toml`
- **THEN** the response is 409 and nothing changes

### Requirement: Full board response receipt recovery

The existing master/device-only GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id} receipt read path SHALL be extended to return full durable decision response receipts as well as FYI receipts, with explicit item kind/action and full annotations. IDs SHALL be unique across response kinds within the owning role. Unknown/wrong-role receipts SHALL return 404; scope tokens SHALL remain forbidden (403), and a Takk browser cookie SHALL grant no Argus API access. Coordinator recovery through the authenticated API proxy SHALL be documented with the role/action pointer emitted in summaries. No new transport SHALL be introduced.

#### Scenario: Full feedback recovery

- **WHEN** an authorized coordinator proxy requests a receipt named by a truncated annotation summary
- **THEN** the existing receipt path returns the original kind/action, types, offsets/context, stored quoted previews and full comments

#### Scenario: Receipt auth boundary

- **WHEN** an Argus plugin scope token requests stored annotation receipt history
- **THEN** 403 is returned even when that role is visible

### Requirement: Range annotation validation and replay

Both existing response endpoints SHALL derive selectable text using the canonical rendered-text projection described in board-decision-page, validate item-scoped ranges against the expected revision, exclude subject/headings/UI controls and reject cross-item ranges. Selected-text hash and offset/context SHALL distinguish identical text; quote previews SHALL truncate safely to 512 UTF-8 bytes while receipts retain the complete anchor. Types and anchors SHALL be part of the normalized durable fingerprint. Overlapping ranges SHALL remain independent records. Logs SHALL include IDs/types/counts/outcomes only, never quoted text, context, comments or hashes.

#### Scenario: Allowed overlap

- **WHEN** two saved annotations overlap or select the same text with distinct IDs
- **THEN** both are valid within the total cap, persist independently and replay without duplication

#### Scenario: Typed durable delivery

- **WHEN** a decision or FYI receives a DELETION with no comment and a COMMENT with text
- **THEN** one existing summary lists both types and quotes, all full comments/range anchors are in receipts and board text is unchanged

#### Scenario: Bad range

- **WHEN** a client submits an offset outside authored text or a hash/context not matching that revision
- **THEN** that action is invalid with no feedback delivery or item mutation

### Requirement: Closed board feedback result context

After receipt replay and existing payload validation, a new feedback action rejected because its owning board item is already resolved SHALL retain outcome `invalid` and include the current resolved item in `item`. Matching receipt replay SHALL still return its original successful result. Changed-payload action ID reuse SHALL remain invalid without closed-item context. Other items in the same request SHALL be judged independently.

#### Scenario: Closed comment beside fresh feedback

- **WHEN** a valid comment targets an item closed since page load and another comment targets an unchanged open item
- **THEN** the closed comment returns invalid with its resolved item and the open comment is committed and returns commented

#### Scenario: Replay before closure

- **WHEN** an accepted comment is replayed with its identical action ID and payload after the item closes
- **THEN** its original commented receipt is returned without another notice

### Requirement: Board work comment responses

The retry-safe FYI actions endpoint SHALL accept `comment` with a non-whitespace note and no choice or annotations for open board actions and todos, including started todos. It SHALL return `commented` and commit the receipt and board owner's notice atomically. A comment SHALL leave the item revision, start state and resolution unchanged. Existing ownership, visibility, revision, and receipt replay checks SHALL apply.

#### Scenario: Retry a work comment after closure

- **WHEN** a work comment is accepted and its identical action ID and payload are retried after closure
- **THEN** the original commented receipt is returned and exactly one coordinator notice exists for that response.

#### Scenario: Submit new feedback after closure

- **WHEN** a new work comment targets an already-resolved action or todo
- **THEN** the response is invalid with the resolved item and no new feedback delivery.

### Requirement: Board task read fields and scope

Role board reads and scoped Decide item reads SHALL include `kind: "task"` and a `task` object for Tasks. The object SHALL include `state`, `effective_state`, `state_detail` when they differ, optional `blocker` with kind and detail, optional `work_link` with kind and ID, optional authored `pr_url`, `allow_no_ci` and `evidence` with link availability, role/node statuses and tracked PR URL, source, state, draft flag, head SHA, CI classification, observation timestamp, freshness and `no_ci_override_active` where applicable. Other kinds SHALL omit `task`. Role-scoped history SHALL honor `include_resolved=true` under existing credentials. Native Decide item reads SHALL require a master or device token and a currently visible coordinator. On `GET /api/hera/roles/{role_id}/board/decide-items`, `include_finished_tasks=true` SHALL include the authorized role's resolved Tasks with their outcomes and notes. Default reads SHALL exclude them. Opting in SHALL leave open counts unchanged and SHALL NOT include historical rows from other kinds. Human board mutation routes SHALL reject Task targets under all credential classes.

#### Scenario: Task state and evidence are read-only

- **WHEN** a master/device client reads Decide items for a rail-visible coordinator with an open Task
- **THEN** it receives the Task's state and evidence, and human board mutation routes reject that Task

#### Scenario: Opt in to finished tasks

- **WHEN** a master/device client requests `include_finished_tasks=true` for a visible coordinator with open and resolved items of several kinds
- **THEN** the result includes the ordinary open rows and only resolved Tasks, with outcome and note, and leaves open counts unchanged
- **AND** a request with the same flag for a hidden coordinator returns 403

#### Scenario: Evidence refresh preserves the authored revision

- **WHEN** a linked PR check status changes
- **THEN** the role board and Decide reads expose new evidence with the same authored revision and the change event retains the same attention unread count

### Requirement: Safe launch policy projections
The authenticated API SHALL serve cache-only `GET /api/launch-routing` (advisory project/backend/model/account/profile/archetype query), `GET /api/launch-routing/policies` (read-only settings summary) and `GET /api/tasks/{id}/launch-route` (last decision plus separately observed model when available). The single-task raw response MAY include an applied `launch_route` projection. A missing policy/record is represented by an empty state, and missing observations SHALL NOT be fabricated from config. The route metadata namespace `argus.launch_routing` SHALL be read-only to metadata clients. Credential paths and tokens SHALL NOT be included.

#### Scenario: Read without mutating
- **WHEN** an authenticated client opens a task form or reads settings
- **THEN** the preview SHALL read existing caches only, with no usage probe, credential lookup, reservation or launch

### Requirement: Hera coordinator creation endpoint

The API SHALL provide `POST /api/hera/orchestrators` accepting `{project, prompt, name?, backend?, model?, account?, branch?}`. It SHALL create a new orchestrator, coordinator role `coord`, binding and task through the same spawn primitive and the same coordinator orientation the TUI uses, and return `201` with `{orchestrator_id, role_id, task_id, name}`. The name SHALL be derived from the prompt when omitted, normalized to a slug, and de-collided; the orientation SHALL name the final orchestrator name. A missing project or prompt, an unknown project, backend or account, or an account no Claude-capable backend supports SHALL return `400`, and a disallowed model SHALL return `422` as task creation does; each creates nothing. The request SHALL require a master or device token.

#### Scenario: Start a coordinator
- **WHEN** a client posts a known project and a prompt
- **THEN** the response is 201 and a coordinator bound to a started task appears in `GET /api/hera`

#### Scenario: Name collision
- **WHEN** the requested name belongs to an active orchestrator
- **THEN** a suffixed name is used and the delivered orientation names it

#### Scenario: Invalid request
- **WHEN** the project is unknown or the prompt is empty
- **THEN** the response is 400 and no orchestrator or task is created

### Requirement: Hera roster carries project-tree fields

`GET /api/hera` SHALL additionally report, per role: `pinned`, `planned`, `cancelled`, `argus_project`, `active`, `session_running`, `shows_needs_input`, `pr_state` (empty when none) and, for coordinator roles, `board_level` (`""`, `info`, `warn` or `critical`, empty when `ui.coordinator_board` is off); and per orchestrator: `agent_count` and `total_cost_usd`, both rolled up across bridged sub-teams as the TUI rail computes them. Existing fields SHALL keep their meaning.

#### Scenario: Pinned and planned roles are visible
- **WHEN** a worker role is pinned, and another is a never-started plan node
- **THEN** the roster marks the first `pinned` and the second `planned`

#### Scenario: Cost includes sub-teams
- **WHEN** a nested sub-coordinator's roles have accrued cost
- **THEN** the parent's `total_cost_usd` includes it while `subtree_cost_usd` is unchanged

#### Scenario: Board urgency
- **WHEN** a coordinator has an unread blocking action
- **THEN** its coordinator role reports `board_level` `critical`

### Requirement: Blocker counts

`GET /api/hera` SHALL carry `board_blockers` on a coordinator role with at least one blocker while `ui.coordinator_board` is on, and omit it otherwise. `GET /api/hera/board/decision-counts` SHALL carry `blocking` on each board that has blockers and as a total. Board item projections SHALL carry `blocker: true` on blockers. Existing counts SHALL be unchanged. Roster and badge reads SHALL use the daemon's cached attention and add no database work.

#### Scenario: Read blocker

- **WHEN** a coordinator's only blocking action has been read
- **THEN** the roster reports `board_unread` 0 and `board_blockers` 1

#### Scenario: No blockers

- **WHEN** a board has no blockers
- **THEN** no `board_blockers` or `blocking` field is sent for it

