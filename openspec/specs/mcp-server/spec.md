# MCP Server

## Purpose

The MCP server exposes Argus capabilities to LLM agents over the Model Context Protocol (Streamable HTTP transport). It surfaces a knowledge-base tool set and, when the daemon wires them in, tools for task lifecycle management, project registration, inter-task messaging, recurring schedules, clipboard staging, and viewable artifacts. The server lets an agent (or an orchestrator agent) drive Argus programmatically without going through the TUI or web UI.
## Requirements
### Requirement: JSON-RPC over Streamable HTTP transport

The server SHALL serve a single MCP endpoint that follows the MCP Streamable HTTP transport: POST carries client-to-server JSON-RPC, GET is a long-lived server-to-client SSE channel, and DELETE acknowledges session termination. JSON-RPC requests (those carrying an `id`) MUST receive a JSON response; pure notifications (no `id`) MUST receive HTTP 202 Accepted with an empty body. Malformed JSON MUST yield a JSON-RPC parse error (code -32700). Unknown methods MUST yield a method-not-found error (code -32601). The request body SHALL be capped (4 MiB) to bound memory.

#### Scenario: Request with id returns a JSON-RPC response

- **WHEN** a POST carries a JSON-RPC request with an `id`
- **THEN** the server returns HTTP 200 with a JSON-RPC response object carrying the same `id`

#### Scenario: Notification returns 202 with empty body

- **WHEN** a POST carries a JSON-RPC message with no `id` (e.g. `notifications/initialized`)
- **THEN** the server returns HTTP 202 Accepted with an empty body and no JSON-RPC response

#### Scenario: Unparseable body is a parse error

- **WHEN** a POST body is not valid JSON
- **THEN** the server returns a JSON-RPC error with code -32700

#### Scenario: Unknown method is method-not-found

- **WHEN** a request names a method the server does not implement
- **THEN** the server returns a JSON-RPC error with code -32601

#### Scenario: GET stream stays open until disconnect or shutdown

- **WHEN** a client opens the GET SSE stream
- **THEN** the connection stays open, emitting periodic keepalive comment frames, and returns only when the client disconnects or the server shuts down

### Requirement: Initialize handshake advertises tool capability

On `initialize` the server SHALL return its server info (name `argus`), advertise the tools capability, include the knowledge-base usage instructions, and echo back the client's requested protocol version (falling back to a default when the client omits it).

#### Scenario: Protocol version is echoed

- **WHEN** a client sends `initialize` with a `protocolVersion`
- **THEN** the response's `protocolVersion` equals the value the client sent

#### Scenario: Missing protocol version falls back to default

- **WHEN** a client sends `initialize` with no `protocolVersion`
- **THEN** the response carries a default protocol version

### Requirement: Tool surface is gated on wired capabilities

`tools/list` SHALL always include the knowledge-base tools. Task tools (and dependency-linking tools) SHALL appear only when task management is wired; clipboard, messaging, and artifact tools SHALL appear only when their dependency AND task management are both wired; schedule tools SHALL appear only when both schedule store and runner are wired. Plugin-registered tools SHALL be unioned in additively, and a registry failure MUST NOT break the listing of built-in tools. Calling a tool whose capability is not wired MUST return a tool error stating the capability is not configured.

#### Scenario: KB tools always listed

- **WHEN** `tools/list` is called on a server with no managers wired
- **THEN** the knowledge-base tools are present in the result

#### Scenario: Task tools appear only when wired

- **WHEN** task management has been wired and `tools/list` is called
- **THEN** the task tools (including the linking tools) appear in the result

#### Scenario: Calling an unwired task tool errors

- **WHEN** a task tool is called on a server where task management is not wired
- **THEN** the response is a tool error indicating task management is not configured

### Requirement: Knowledge-base tools

The server SHALL expose tools to search, read, list, ingest, and delete knowledge-base documents. Search input SHALL be sanitized and an empty post-sanitization query MUST return a no-results message rather than an error. Ingest and delete paths MUST be vault-relative with no escaping (`..` components or absolute paths rejected, and resolved paths that escape the configured vault directory rejected). Ingest MUST require both a non-empty path and content. When a vault path is configured, ingest SHALL write the document back to the vault and delete SHALL remove the vault file.

#### Scenario: Empty query after sanitization

- **WHEN** `kb_search` is called with a query that sanitizes to empty
- **THEN** the result reports no results and is not flagged as an error

#### Scenario: Path traversal rejected on ingest and delete

- **WHEN** `kb_ingest` or `kb_delete` is called with a path containing `..` or an absolute path
- **THEN** the response is a tool error reporting an invalid path

#### Scenario: Ingest requires path and content

- **WHEN** `kb_ingest` is called without a path or without content
- **THEN** the response is a tool error reporting path and content are required

### Requirement: Task creation with worktree

`task_create` SHALL require a project and a prompt, derive the name from the prompt when omitted, create a worktree, start the agent session immediately, and return a summary including the task ID, name, status, and project. It MAY accept an optional `base_branch` start point (for stacked-PR workflows). It MUST cap concurrent creations and reject when the limit is exceeded. When `name` is supplied, it SHALL be idempotent on the `(name, project)` pair: an existing non-archived match errors unless `upsert: true` is passed, in which case the existing task is returned unchanged.

#### Scenario: Missing required fields

- **WHEN** `task_create` is called without a project or without a prompt
- **THEN** the response is a tool error naming the missing field

#### Scenario: Duplicate name without upsert errors

- **WHEN** `task_create` is called with a `name` matching an existing non-archived task in the same project and `upsert` is not set
- **THEN** the response is a tool error reporting the task already exists and suggesting `upsert: true`

#### Scenario: Duplicate name with upsert returns the existing task

- **WHEN** `task_create` is called with a duplicate `(name, project)` and `upsert: true`
- **THEN** the existing task is returned unchanged with a summary indicating it already exists

#### Scenario: Concurrent-create limit enforced

- **WHEN** more than the allowed number of `task_create` calls are in flight at once
- **THEN** further calls return a tool error reporting too many concurrent task creations

### Requirement: Task read and listing

`task_list` SHALL list non-archived tasks, optionally filtered by status, project, and plan_slug, and report a no-tasks message when none match. `task_get` SHALL require an `id`, error when the task is not found, and render the task's details including its dependency state, surfacing the subset of dependencies that have not yet reached complete (or are missing) as the blocking set.

#### Scenario: List filters by status

- **WHEN** `task_list` is called with a `status` filter
- **THEN** only non-archived tasks whose status matches are returned

#### Scenario: Get unknown task errors

- **WHEN** `task_get` is called with an `id` that does not exist
- **THEN** the response is a tool error reporting the task was not found

#### Scenario: Get surfaces unresolved dependencies as blocking

- **WHEN** `task_get` is called on a task with dependencies that have not all reached complete
- **THEN** the rendered details include the unresolved dependencies as the blocked-by set

### Requirement: Caller identity resolved by id or cwd

Tools invoked by an agent that does not know its own task ID (archive, rename, complete, set-result, clipboard, messaging, artifacts, and the native `hera_*` tools) SHALL resolve the task from an explicit `id` or, failing that, from a `cwd` matched against task worktree paths using longest-prefix-wins with separator guarding so sibling worktrees do not collide. A `worktree_path` is NOT a stable unique key across a task's full lifecycle — argus reuses a worktree directory when a task name/branch is reused after the prior task moved to in_review/complete/archived without its worktree being cleared (BUG-059) — so when two or more tasks tie for the longest matching worktree path (which, since prefixes of one string at a fixed length are identical, means those tasks share the exact same worktree value), resolution SHALL disambiguate rather than silently pick whichever task was listed first: archived matches are dropped; if exactly one non-archived match remains, that task resolves; otherwise, if exactly one non-archived match is `in_progress` (the running session making the call), that task resolves; otherwise the call MUST fail with a tool error naming the candidate tasks rather than guess. When neither an `id` nor a matching `cwd` is provided, the tool MUST return a tool error.

Derived from: `internal/mcp/server.go:1620` (`resolveTask`), `internal/mcp/server.go:1668` (`disambiguateCwdMatches`), `internal/mcp/server.go:1708` (`CwdAmbiguousError`).

#### Scenario: Resolve by exact worktree cwd

- **WHEN** a tool is called with a `cwd` equal to or nested inside a task's worktree
- **THEN** the operation targets that task

#### Scenario: Sibling worktree with shared prefix does not match

- **WHEN** a `cwd` shares a string prefix with a worktree but is not that worktree or a child of it
- **THEN** that task is not selected

#### Scenario: Neither id nor matching cwd

- **WHEN** a tool is called with no `id` and a `cwd` that matches no worktree
- **THEN** the response is a tool error

#### Scenario: A stale task sharing a worktree does not shadow the live task

- **WHEN** a `cwd` matches the worktree of both an archived (or in_review/complete) task and a single `in_progress` task
- **THEN** resolution selects the `in_progress` task, regardless of which task the underlying list returns first

#### Scenario: Two live tasks sharing a worktree is refused, not guessed

- **WHEN** a `cwd` matches the worktree of two or more tasks that are all non-archived and none, or more than one, is uniquely `in_progress`
- **THEN** the response is a tool error naming the candidate task IDs, and no task is silently selected

### Requirement: Task lifecycle transitions

`task_stop` SHALL send a stop signal (reporting an eventual transition to in_review) and require an `id`. `task_complete` SHALL set status to complete (stamping the end time) and be a no-op when already complete; it does not itself stop a running session; the session is stopped once idle by the agent-execution capability's finished-session check. `task_archive` SHALL set or toggle the archived flag, report a no-op when the requested state already holds, and on archive best-effort clear queued messages for the task; an archived task's session is likewise stopped once idle by that check. `task_rename` SHALL require a non-empty, length-capped name, update only the display name, and report a no-op when the name is unchanged.

#### Scenario: Stop requires id

- **WHEN** `task_stop` is called without an `id`
- **THEN** the response is a tool error reporting id is required

#### Scenario: Complete is a no-op when already complete

- **WHEN** `task_complete` resolves a task already in complete status
- **THEN** the task is unchanged and the result reports it is already complete

#### Scenario: Archive toggles when no explicit state given

- **WHEN** `task_archive` resolves a task and no `archived` value is supplied
- **THEN** the archived flag is flipped to its opposite value

#### Scenario: Rename rejects empty name

- **WHEN** `task_rename` is called with a name that is empty after trimming
- **THEN** the response is a tool error reporting name is required

### Requirement: Structured task result storage

`task_set_result` SHALL require a `result` that is a JSON object (arrays, scalars, and bare strings rejected), re-encode it canonically before storing, enforce a serialized-size cap, and persist it as last-write-wins. The daemon SHALL NOT interpret the payload.

#### Scenario: Non-object result rejected

- **WHEN** `task_set_result` is called with a `result` that is not a JSON object
- **THEN** the response is a tool error reporting the result must be a JSON object

#### Scenario: Oversized result rejected

- **WHEN** the canonically-serialized result exceeds the size cap
- **THEN** the response is a tool error reporting the size limit

> Note: the `task_link` / `task_unlink` / `task_deps` / `task_halt_downstream` /
> `task_set_plan_slug` dependency-linking tools were retired together with the
> `depends_on` DAG; Hera (coordinator-driven worker spawning) is the single
> orchestration model. See the hera-coordination spec.

### Requirement: Inter-task messaging

`task_message_send` SHALL require a recipient `to` and a `body`, resolve the sender by id/cwd, reject when the recipient does not exist, default the kind to note, and persist a durable message; it MUST translate body-too-large, self-send, inbox-full, and rate-limit failures into clear tool errors, and when a nudger is wired best-effort write a notification line to a live recipient's session. `task_inbox` SHALL return messages addressed to the caller oldest-first (defaulting to unread-only) without auto-acking them, supporting sender and since filters and a capped limit. `task_message_ack` SHALL require a non-empty, capped list of message IDs and mark the caller's matching messages read, silently ignoring IDs not belonging to the caller. `task_ask` SHALL send a question and, when given a positive timeout within the cap, block for a reply, otherwise return immediately with the question ID.

#### Scenario: Send requires recipient and body

- **WHEN** `task_message_send` is called without `to` or without `body`
- **THEN** the response is a tool error naming the missing field

#### Scenario: Send to unknown recipient rejected

- **WHEN** `task_message_send` targets a `to` that does not resolve to a task
- **THEN** the response is a tool error reporting the recipient was not found

#### Scenario: Inbox defaults to unread only

- **WHEN** `task_inbox` is called without `unread_only`
- **THEN** only unread messages addressed to the caller are returned, oldest first, and not marked read

#### Scenario: Ask with zero timeout returns immediately

- **WHEN** `task_ask` is called with `timeout_seconds` of 0
- **THEN** the question is sent and the result returns the question ID for polling without blocking

#### Scenario: Ask timeout over the cap rejected

- **WHEN** `task_ask` is called with `timeout_seconds` above the maximum
- **THEN** the response is a tool error reporting the timeout cap

### Requirement: Schedule management

The server SHALL expose tools to list, create, update, delete, and run-now scheduled tasks. `schedule_create` SHALL require name, project, and prompt, accept exactly one of a cron `schedule` or a future RFC3339 `run_once_at`, reject a past one-shot timestamp, default to enabled, validate the schedule, and precompute the next run time. `schedule_update` SHALL apply only the supplied fields, reject supplying both a non-empty cron schedule and a non-empty one-shot timestamp in the same call, auto-clear the opposing cadence field when one is set, and recompute the next run time when the cadence changes. `schedule_run_now` SHALL fire the schedule out of cycle and report the created task.

#### Scenario: Create requires a future one-shot timestamp

- **WHEN** `schedule_create` is given a `run_once_at` that is not in the future
- **THEN** the response is a tool error reporting the timestamp must be in the future

#### Scenario: Update rejects both cadences at once

- **WHEN** `schedule_update` is given both a non-empty `schedule` and a non-empty `run_once_at`
- **THEN** the response is a tool error reporting that only one cadence may be specified

#### Scenario: Run-now creates a task

- **WHEN** `schedule_run_now` is called with a valid schedule id
- **THEN** a fresh task is created from the schedule and the result reports its id and name

### Requirement: Clipboard staging

`argus_clipboard_set` SHALL require non-empty text, resolve the target task by id/cwd, and stage the text for the user to copy via a single gesture (it does not write to the OS clipboard directly). It MUST report a tool error when the clipboard capability is not wired.

#### Scenario: Empty text rejected

- **WHEN** `argus_clipboard_set` is called with empty text
- **THEN** the response is a tool error reporting text is required

#### Scenario: Staged text reported

- **WHEN** `argus_clipboard_set` is called with text for a resolvable task
- **THEN** the text is staged and the result confirms how many bytes were staged for the task

### Requirement: Viewable artifact registration

`artifact_register` SHALL require a source `path`, resolve the owning task by id/cwd, sanitize the destination basename (rejecting path separators and `..`), determine the artifact type from an explicit valid value (html, markdown, pdf, image, text, audio, or video) or infer it from the extension, copy the source file into durable per-task storage under a size cap, and persist a manifest row (last-write-wins per filename). The size cap SHALL be type-dependent: audio and video artifacts (streamed and scrubbed via HTTP Range requests rather than loaded whole) SHALL have a substantially larger cap than the inline-rendered types (html, markdown, pdf, image, text). When the manifest write fails after the copy, the copied bytes MUST be removed so no unreferenced file is left behind.

#### Scenario: Path required

- **WHEN** `artifact_register` is called without a `path`
- **THEN** the response is a tool error reporting path is required

#### Scenario: Invalid explicit type rejected

- **WHEN** `artifact_register` is called with a `type` that is not a recognized artifact type
- **THEN** the response is a tool error listing the valid types (html, markdown, pdf, image, text, audio, video)

#### Scenario: Oversized artifact rejected against its type's cap

- **WHEN** the source file exceeds the size cap for its resolved artifact type
- **THEN** the response is a tool error reporting the cap and no manifest row is created

#### Scenario: Audio/video registration under the larger media cap

- **WHEN** an audio or video file is registered whose size is under the media cap but over the default (html/markdown/pdf/image/text) cap
- **THEN** registration succeeds and the manifest row records the audio/video type

### Requirement: Plugin tool registry and proxying

Plugin-registered tools SHALL be name-scoped (a tool name MUST start with its scope prefix and contain only an allowlisted character set), validated against size caps and a per-scope tool count limit, and persisted with a last-seen heartbeat. Registering an existing name from a different scope MUST be rejected. A `tools/call` for a registered plugin name SHALL be proxied as an HTTP POST to the plugin's callback URL, returning the plugin's MCP-native result; a non-2xx plugin response or decode failure MUST surface as a tool error. Idle tools (no heartbeat within the idle window) SHALL be sweepable, and a successful invocation MUST refresh the heartbeat.

#### Scenario: Name must carry the scope prefix

- **WHEN** a plugin registers a tool whose name does not start with `<scope>_`
- **THEN** the registration is rejected with a scope-prefix error

#### Scenario: Cross-scope name collision rejected

- **WHEN** a scope tries to register a tool name already owned by a different scope
- **THEN** the registration is rejected

#### Scenario: Plugin call proxied to callback

- **WHEN** `tools/call` names a registered plugin tool
- **THEN** the server POSTs the input to the plugin's callback URL and returns the plugin's tool result

#### Scenario: Plugin error surfaced as tool error

- **WHEN** the plugin callback returns a non-2xx status or an undecodable body
- **THEN** the response is a tool error describing the plugin failure

### Requirement: Profile resolution tool

The MCP `profile_resolve` tool SHALL expose backend-keyed archetype model choices. When a caller supplies a backend, the tool SHALL identify the model selected for that backend while retaining the full backend-keyed choices for consumers that need to dispatch across backends. A missing, invalid, or unsupported selection SHALL use the existing fail-open response contract.

#### Scenario: Codex profile resolution

- **WHEN** a caller resolves a valid profile for backend `codex`
- **THEN** the result identifies each archetype's Codex model choice rather than a Claude model alias

### Requirement: Task context reset via task_recycle

The system SHALL expose a `task_recycle` tool, gated on both task management (`taskMgmtEnabled`) and a wired recycler (`SetTaskRecycler`) being configured. It SHALL resolve its target task the same way other task tools do (`id`, or `cwd` matched against worktree paths), require a non-empty `handoff_note` capped at 16 KiB, and invoke the task-recycle primitive (see the `task-recycle` capability) with the resolved task ID and handoff note. A successful call SHALL return before the restart happens — it schedules the recycle, it does not wait for it.

#### Scenario: Tool hidden without a wired recycler

- **WHEN** task management is configured but `SetTaskRecycler` has not been called
- **THEN** `task_recycle` does not appear in `tools/list` and calling it by name errors

#### Scenario: Empty handoff_note rejected

- **WHEN** `task_recycle` is called with an empty or whitespace-only `handoff_note`
- **THEN** the call errors without invoking the recycler

#### Scenario: Oversized handoff_note rejected

- **WHEN** `handoff_note` exceeds the configured byte cap
- **THEN** the call errors without invoking the recycler

### Requirement: task_create account selection and inheritance

`task_create` SHALL accept optional `account`, `caller_id` and `cwd` parameters. An explicit `account` (`"default"` included) SHALL be used as given; when the task store exposes configuration, an unknown account SHALL return a tool error. Without `account`, a caller identified by `caller_id` or `cwd` SHALL pass its own stored account to the new task as an inherited account only when that account is non-blank and the caller is not routed; a blank-account or routed caller SHALL pass no account so the new task is routed. An inherited account that cannot run the backend SHALL fail the call. When the caller cannot be resolved, the account SHALL resolve through the project/global default and the miss SHALL be logged.

#### Scenario: Worker spawned by an agent inherits its account
- **WHEN** a task pinned to `personal` calls `task_create` with its `caller_id` and no `account`
- **THEN** the new task runs on `personal`

#### Scenario: Unknown explicit account
- **WHEN** `task_create` is called with `account: "nope"`
- **THEN** the response is a tool error and no task is created

#### Scenario: Routed caller lets the child route
- **WHEN** a routed task on `personal` calls `task_create` with its `caller_id` and no `account`
- **THEN** the new task's account comes from routing and it is marked routed

#### Scenario: Blank-account caller lets the child route
- **WHEN** a task with a blank stored account calls `task_create` with its `caller_id` and no `account`
- **THEN** the child is routed, not pinned to `default`

### Requirement: task_create sandbox override

`task_create` SHALL accept an optional `sandbox_override` of `"enabled"` or
`"disabled"` (empty or omitted means inherit) and pass it through to task
creation so it is persisted as the task's sandbox override. Any other value
SHALL be rejected with a tool error before a task is created. `"disabled"` SHALL
be rejected unless the calling task is identified (via `caller_id` or `cwd`) and
is not sandboxed; `"enabled"` SHALL always be accepted.

#### Scenario: Force-enable sandbox
- **WHEN** `task_create` is called with `sandbox_override: "enabled"`
- **THEN** the created task carries `SandboxOverride == "enabled"`

#### Scenario: Omitted inherits
- **WHEN** `task_create` is called without `sandbox_override`
- **THEN** the created task carries an empty override

#### Scenario: Invalid value
- **WHEN** `task_create` is called with `sandbox_override: "maybe"`
- **THEN** it returns a tool error and creates no task

#### Scenario: Disabled from a sandboxed caller
- **WHEN** `task_create` is called with `sandbox_override: "disabled"` by a sandboxed task
- **THEN** it returns a tool error and creates no task

#### Scenario: Disabled from an unsandboxed caller
- **WHEN** `task_create` is called with `sandbox_override: "disabled"` by an identified unsandboxed task
- **THEN** the created task carries `SandboxOverride == "disabled"`

#### Scenario: Disabled with unidentified caller
- **WHEN** `task_create` is called with `sandbox_override: "disabled"` and no resolvable caller
- **THEN** it returns a tool error and creates no task

#### Scenario: Disabled from an archived caller
- **WHEN** `task_create` is called with `sandbox_override: "disabled"` by an archived task
- **THEN** it returns a tool error and creates no task

#### Scenario: Upsert conflicting with the requested override
- **WHEN** `task_create` is called with `upsert: true` and a `sandbox_override` that conflicts with the existing task's sandboxed state
- **THEN** it returns a tool error instead of the existing task

Identity is self-reported (`caller_id`/`cwd`), so the `"disabled"` guard prevents accidental escalation but is not a security boundary.

### Requirement: Read-only daemon API tool

The server SHALL expose an `argus_api_get` tool when the daemon has wired the REST API into the MCP server. The tool SHALL accept a single `path` argument and perform a GET against the daemon's REST API in-process through the same router and handlers that serve HTTP clients. It SHALL NOT accept a method argument and SHALL NOT dispatch any route that is not registered as a `GET /api/...` route. Streaming routes SHALL be refused. The caller SHALL be treated as a non-master authenticated principal, so master-only handlers refuse. A 2xx response SHALL return the response body as the tool result; any other status SHALL be a tool error carrying the status and body. The tool SHALL NOT read, send, or return the API token, and any occurrence of the master token in a response body SHALL be redacted. The tool description SHALL list the commonly useful routes.

#### Scenario: GET route returns the body

- **WHEN** an agent calls `argus_api_get` with `path` `/api/tasks`
- **THEN** the tool result is the JSON body the REST handler produced

#### Scenario: Unknown route is a clean error

- **WHEN** the path matches no `GET /api/` route
- **THEN** the tool returns an error naming HTTP 404 and does not return dashboard HTML

#### Scenario: Mutating routes are unreachable

- **WHEN** the path names a route that exists only for POST, PUT, or DELETE
- **THEN** the tool returns an error and no handler runs

#### Scenario: Path traversal and absolute URLs are rejected

- **WHEN** the path contains `..` (raw or percent-encoded), a scheme or host, a backslash, a fragment, or control characters
- **THEN** the tool returns a validation error before any routing

#### Scenario: Master-only routes refuse

- **WHEN** the path names a GET route guarded by the master-token check
- **THEN** the tool returns the handler's 403 as an error

#### Scenario: Token never appears in output

- **WHEN** a handler's response body contains the master token
- **THEN** the tool output contains `[redacted]` in its place

#### Scenario: Tool is absent until wired

- **WHEN** the daemon has not wired the REST API (API disabled)
- **THEN** `tools/list` does not include `argus_api_get`

### Requirement: task_move_account tool

The server SHALL expose a `task_move_account` tool taking `task_id`, `account` (a configured account, `default`, or `auto`), an optional `force` (interrupt a busy session), and optional `caller_id` / `cwd`. It SHALL perform the account-move operation and resume the task's session, returning the source account, the target account, and whether the conversation was resumed. Every rejection of the account-move operation SHALL be returned as a tool error naming the reason. A call whose `caller_id`, or whose `cwd` resolved to a task, equals `task_id` SHALL be rejected with an error saying a task cannot move itself and that the user or its coordinator must move it. The tool description SHALL say that moving copies the conversation into the target account and that `GET /api/accounts` (via `argus_api_get`) shows each account's usage.

#### Scenario: Coordinator moves a stuck worker
- **WHEN** a coordinator calls `task_move_account` with a worker's `task_id`, `account: "auto"`, and its own `caller_id`, and `personal` has the lowest usage among the other accounts
- **THEN** the worker resumes on `personal` and the result names the source account and `personal`

#### Scenario: Self-move rejected
- **WHEN** a task calls `task_move_account` with its own ID as both `task_id` and `caller_id`
- **THEN** the response is a tool error and nothing changes

#### Scenario: Busy target rejected
- **WHEN** the named task's session is actively producing output and `force` is not set
- **THEN** the response is a tool error and nothing changes

### Requirement: sandbox_propose_write_paths records a pending proposal and nothing else

The MCP server SHALL expose `sandbox_propose_write_paths` taking `paths` (array of `{path, reason}`) and `id` or `cwd` to resolve the requesting task. It SHALL validate per the sandbox-execution requirement, create a pending proposal, and return its id and status. It SHALL NOT modify any configuration. The MCP server SHALL NOT expose any tool that approves, rejects, edits or applies a proposal.

#### Scenario: Batch proposal via cwd

- **WHEN** an agent calls the tool with `cwd` inside its worktree and three valid paths
- **THEN** one pending proposal with three entries is created for that task's project

#### Scenario: No decision tool exists

- **WHEN** `tools/list` is requested
- **THEN** no tool name permits approving or rejecting a sandbox proposal

#### Scenario: Per-task cap

- **WHEN** a task already has 10 pending proposals
- **THEN** a new distinct proposal is rejected with an explanatory error

### Requirement: Backend selection for MCP task creation

MCP `task_create` SHALL accept an optional `backend` string. When creating a new task, a configured backend name SHALL be passed as an explicit selection to shared task creation. The supported `dynamic` selector SHALL use existing dynamic routing. Backend selection SHALL use existing account compatibility and sandbox rules.

MCP `task_create` SHALL accept an optional boolean `use_default_backend`. When true and no explicit `backend` was provided, new task creation SHALL select the effective global `defaults.backend` from the daemon configuration read for that creation, bypassing the destination project's backend selection. A configured concrete backend SHALL remain selected even when usage tiers would normally pick another backend; account selection and validation SHALL remain in effect. The reserved `dynamic` value SHALL retain the existing dynamic routing semantics and persist only the concrete result. A missing or unknown global default SHALL fail rather than switch to another backend. A non-empty explicit `backend` SHALL take precedence over the flag.

#### Scenario: Create with an explicit backend

- **WHEN** `task_create` creates a task with a configured backend name
- **THEN** the named backend is selected even when the project has a different default

#### Scenario: Create without a backend

- **WHEN** `task_create` creates a task with the backend omitted or empty and `use_default_backend` not enabled
- **THEN** the existing task routing behavior applies

#### Scenario: Choose dynamic routing

- **WHEN** `task_create` creates a task with `backend: "dynamic"`
- **THEN** the existing dynamic routing rules select the backend

#### Scenario: Unknown backend

- **WHEN** `task_create` would create a new task with an unknown backend
- **THEN** it returns a tool error before creating a worktree, task row, or session

#### Scenario: Upsert reuses an existing task

- **WHEN** `task_create` finds an existing task with the same name and project and upsert returns that task
- **THEN** the task's backend stays unchanged

#### Scenario: Concrete default wins over a project backend and another usage tier

- **WHEN** `task_create` requests `use_default_backend: true` and the current global default is a configured concrete backend
- **THEN** the task starts on that backend even if the destination project or usage tiers prefer another backend

#### Scenario: Next creation uses a changed default

- **WHEN** the effective global default is changed between two fresh requests with `use_default_backend: true`
- **THEN** the later request uses the new default without restarting the daemon

#### Scenario: Dynamic remains dynamic

- **WHEN** `use_default_backend: true` is requested and the global default is `dynamic`
- **THEN** backend routing selects a concrete backend from the configured tiers rather than using the project backend or persisting `dynamic`

#### Scenario: Invalid default

- **WHEN** `use_default_backend: true` is requested and the effective global default is blank or is neither a configured backend nor `dynamic`
- **THEN** creation returns an error without creating a worktree or task

#### Scenario: Inherited account cannot run the default backend

- **WHEN** `use_default_backend: true` selects a concrete backend incompatible with the caller's inherited pinned account
- **THEN** creation fails with the existing incompatible-account error rather than switching accounts or backends

#### Scenario: Explicit backend takes precedence

- **WHEN** `task_create` has both a non-empty `backend` and `use_default_backend: true`
- **THEN** the explicit backend selection applies

### Requirement: Project management tools

When a project store is wired, the MCP server SHALL expose `project_list`, `project_create`, and `project_update`. It SHALL NOT expose `project_delete`. The tools SHALL persist through the same project store the REST `/api/projects` handlers use, so a successful create or update is immediately visible to `GET /api/projects`, `GET /api/projects/full`, `argus_projects`, `argus_api_get`, and `task_create` with no daemon restart.

`project_list` SHALL return every live project (database rows plus config.toml overlay) with name, path, branch, backend, profile, account, and sandbox_mode.

`project_create` SHALL require `name` and `path`. `name` MUST pass the same project-name rules as REST rename (non-empty, not `.` or `..`, no path separators or control characters). `path` MUST be absolute or `~`-prefixed and resolve to an existing directory that is a git repository. A duplicate name, including a name defined in config.toml, SHALL be rejected. Optional `branch` SHALL be stored as given, except that a value starting with `-` or containing control characters SHALL be rejected; when omitted, the server SHALL default it from the repo's remote HEAD or the usual `origin/master` / `origin/main` fallbacks. Optional `backend`, `profile`, and `account` SHALL be validated against live config. Optional `sandbox_mode` MAY be `inherit` (default) or `enabled`; `disabled` and any sandbox path-grant fields SHALL be rejected.

`project_update` SHALL require `name` of an existing project, apply only supplied fields, preserve omitted profile and sandbox grants, and accept optional `new_name` under the same rename rules as REST. A config.toml-defined project SHALL be rejected. `project_update` SHALL apply the same sandbox_mode limits as create, and SHALL NOT change a project whose sandbox is forced `enabled` back to `inherit`. It SHALL validate every supplied field before its first write, so a rejected call changes nothing.

After a committed create, update, or rename the server SHALL emit `config.changed` with `{"resource":"projects","name":...}`.

#### Scenario: Create registers a repo for later task_create

- **WHEN** `project_create` is called with a new name and an existing git repo path
- **THEN** the project is stored and `project_list` plus the project map used by `task_create` include it

#### Scenario: Duplicate name is rejected

- **WHEN** `project_create` uses a name that already exists
- **THEN** the call returns a tool error and the stored project is unchanged

#### Scenario: Missing path is rejected

- **WHEN** `project_create` is called with a path that does not exist or is not a directory
- **THEN** the call returns a tool error and nothing is stored

#### Scenario: Sandbox cannot be weakened

- **WHEN** `project_create` or `project_update` requests `sandbox_mode` `disabled` or a sandbox extra-write / deny-read grant
- **THEN** the call returns a tool error and the stored sandbox settings are unchanged

#### Scenario: A forced-on sandbox stays on

- **WHEN** `project_update` requests `sandbox_mode` `inherit` for a project whose sandbox is `enabled`
- **THEN** the call returns a tool error and the project is unchanged

#### Scenario: A rejected update changes nothing

- **WHEN** `project_update` supplies `new_name` together with an invalid field
- **THEN** the call returns a tool error and the project keeps its old name and values

#### Scenario: Tools stay hidden until the store is wired

- **WHEN** `tools/list` is called on a server with no project store
- **THEN** `project_list`, `project_create`, and `project_update` are absent

