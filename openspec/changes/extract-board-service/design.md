## Context

Hera stores coordinator and standalone task boards in Argus SQLite. MCP resolves caller identity from working directory to task and live binding. The board tables hold items, answers, annotations and idempotent receipts. Human responses can atomically insert a self-addressed `hera_messages` row for later delivery. Argus serves Decide, issues scoped launch tickets, and feeds the TUI, web and macOS clients. [Board storage](../../../internal/db/hera_board.go), [MCP facade](../../../internal/mcp/hera_board.go), [task board ownership](../../../internal/db/hera_task_board.go), [Decide routes](../../../internal/api/routes.go), [delivery](../../../internal/api/push.go).

Argus also uses board state in archive checks and FYI forwarding, computes Task evidence from local work links and PR state, and coordinates resident approval items with permission grants. Those dependencies determine the integration boundary. [Archive](../../../internal/db/hera_archive.go), [Task evidence](../../../internal/daemon/board_task_evidence.go), [resident approvals](../../../internal/db/resident_approval.go).

The standalone product is Delphi. The name follows Argus, Hera, and Iris and refers to agents consulting a human for decisions. The binary and Claude Code plugin are named `delphi`, and the working repository name is `delphi`. The API uses board, item, and response terminology.

## Goals and non-goals

- Let any agent post durable work and receive human feedback through a separately deployable service. Make REST, MCP and a hosted browser board available independently of Claude Code.
- Let installers choose how boards are owned, what types exist and how answer delivery works. Provide decision, FYI, action and todo presets with short guidance that agents can use to choose the right type.
- Preserve current Argus board flows, including team and standalone task boards, attention counts, Decide, Task evidence and resident approval safeguards.
- Keep orchestration, git/PR evidence, execution policy and PTY ownership with Argus. Commands submitted as board content are descriptions for the human or agent.

## Decisions

### One independently deployable service

```mermaid
flowchart LR
    Human[Human browser] -->|Hosted board| Service
    Agent[Generic agent] -->|MCP| Service
    Claude[Claude Code plugin and mod] -->|MCP and HTTP polling| Service
    Codex[Manually launched Codex] -->|Skills and MCP pull| Service
    subgraph Board[Delphi]
        Service[REST API, MCP and hosted UI]
        Service --> Store[(Boards, revisions, receipts and events)]
    end
    Clients[Argus TUI, web and macOS] -->|Existing Argus contracts| Argus[Argus daemon]
    ArgusAgent[Argus-managed agent] -->|Existing Hera MCP| Argus
    Argus <-->|Versioned REST| Service
    Argus -->|Hera inbox, PTY and bridge| ArgusAgent
```

Run Delphi as a long-lived process alongside Argus on loopback or on a reachable HTTPS host. It owns its own database and release lifecycle. Argus production uses HTTP in both deployments. In-process interfaces and test doubles are useful inside Argus for tests. A second embedded board engine would create competing stores and an extra cutover path. The daemon is the sole Argus board client and reads the Delphi endpoint and scoped integration credential from operator config.

### API and access

Sketch for versioned JSON REST. MCP calls the same application operations as REST and exposes resolve/create/list boards, list/post/update items, supported transitions and inbox poll/ack. The hosted page also uses the same authorization and mutation rules.

| Surface | Purpose |
| --- | --- |
| `POST /v1/boards/resolve`, `GET/POST /v1/boards`, `GET/PATCH /v1/boards/{board}` | Resolve a configured default, list accessible boards, create a named board, or manage its settings and membership. |
| `GET /v1/boards/{board}/types`, `GET/PUT /v1/type-config/{type}` | Discover the board's enabled types and usage guidance. Authorized type authors publish versioned definitions in the installation namespace. |
| `GET/POST /v1/boards/{board}/items`, `GET/PATCH /v1/boards/{board}/items/{item}` | Filter, paginate, create or update items. List snapshots include counts and a replay cursor. Writes use expected revisions where applicable. |
| `POST /v1/boards/{board}/responses`, `GET /v1/boards/{board}/receipts/{action}` | Submit answers, comments, annotations or allowed transitions. Return per-action outcomes and durable receipts for uncertain retries. |
| `GET /v1/events?after=…&wait=…`, `GET /v1/inbox`, `POST /v1/inbox/ack` | Bounded long-poll for scoped events and durable recipient inbox replay. Acks advance only the named consumer or explicitly handled inbox entries. |
| `POST /v1/agent-sessions`, `POST /v1/human-tickets`, `POST /v1/human-sessions` | Mint least-privilege agent sessions or exchange a short-lived one-use human launch ticket. |
| Integration-scoped import and lifecycle operations | Stage migrated objects with stable source keys. Support guarded board freezes and atomic board-to-board FYI forwarding for Argus. |

Separate installer/admin, integration, agent and human principals. Agent/session credentials bind to a registered agent and session, with board and operation grants, expiry, rotation and revocation. A local launcher supplies stable project/session keys. A caller-provided cwd, project label, thread ID or board ID supplies context only. Authorization rechecks membership on each operation and poll. Agent roles can post and perform permitted agent transitions. Human credentials authorize answering only on their granted boards. Integration delegation preserves the audited actor and is scoped to its installation. Type authorship and board creation are distinct capabilities.

For hosted human pages, use a short-lived one-use ticket carried in a URL fragment, remove it before exchange, and establish an expiring board-scoped same-origin session. Keep service credentials out of browser storage and URLs. Use TLS off loopback, no-store responses for protected data, Origin and CSRF checks for cookie-authenticated mutations, and safe rendering of user text and links. Argus keeps its own existing launch ticket and session, rechecks Argus visibility, then calls the service server-to-server.

### Declarative types and board ownership

Every item has a board ID, stable item ID, type ID and version, subject/body, revision, timestamps, actor identity, and a field-value map. Type definitions are data. The proposed schema has these parts.

| Property | Contract |
| --- | --- |
| `id`, `version`, `label`, `plural_label`, `purpose` | Stable namespaced type ID and immutable published version. `purpose` is a required short description of when an agent should use the type. Existing items retain their version until an explicit validated migration. |
| `fields[]` | Ordered field definitions with key, label, primitive or supported structured renderer, required flag and bounds. Support text, boolean, timestamp, enum, references, and structured options with stable keys, recommendation and rationale. |
| `initial_state`, `states[]`, `transitions[]` | State IDs/labels, terminal flag, and allowed transitions with source/target, actor role, required input fields, and built-in predicates such as note required for an alternate choice. The server validates every change. A transition can keep the item open. |
| `presentation` | Group label, ordering, attention/read behavior and rendering hints selected from supported primitives. Unknown optional hints fall back to labeled field values. |
| `delivery` | Opt-in event rules by transition and recipient role, including silent transitions and one summary per accepted board batch. |

Decision presets support free-text and structured answers, plus comments that leave the decision open. FYI supports read, comment and silent dismissal. Action can describe a blocking command, defer or record completion. Todo can describe a trigger, track readiness and record start or completion. Blocking and deferred attention use declarative rules. Commands and triggers are descriptors for clients and agents. Type declarations carry no executable callbacks, templates that execute code, or authority to change access policy. The generic UI renders controls from transition grants and fields. Installations can enable seven or more arbitrary types within resource limits. Argus registers namespaced Task and resident approval types with integration-only writes to evidence or approval projection fields. Specialized Argus affordances use those fields on its existing surfaces.

Expose an authorized board's enabled types and current purpose descriptions through REST and MCP type discovery. A skill loads that catalog before selecting a type, so caller-defined types get the same guidance as the defaults. Purpose text is descriptive and has no effect on permissions or transitions.

| Default type | Agent guidance |
| --- | --- |
| Decision | Use when a human choice or answer determines how work proceeds. |
| FYI | Use when a human should know something and can acknowledge or comment on it. |
| Action | Use when a human needs to take a concrete step, including one that blocks the agent. |
| Todo | Use to track future work the agent can take up when it is ready or authorized to start. |

An item can cite another item in a reference field. A future type behavior could defer work until the referenced item is answered or completed. Park automatic dependencies until standalone use shows which cases need them, then specify what counts as satisfying a dependency and how cycles, access, and deleted targets behave.

An installer's config selects `ownership.mode` (`project`, `session` or `named`), the namespace, optional default board name and `allow_manual_override`. Project resolves to an installation-scoped key registered by the local launcher from a configured project identity or canonical Git root, with linked worktrees mapped to the same project by default. Session resolves to a stable registered session key across reconnects. Named resolves to the configured stable name. If the required context is missing, return an actionable error. Authorized resolution is idempotent on the namespace and ownership key. When overrides are enabled, an agent granted board creation can explicitly create a named board and pass its ID on posts or select it for the session. An explicit target still requires access. Selection does not change other agents' defaults or move prior items. Argus configures explicit role/task bindings based on its own stable identities.

### Events and delivery adapters

An accepted mutation commits item state, relevant receipt and events/inbox records together. Responses match action ID and payload fingerprint on retry, return a conflict for ID reuse with a different payload, and use revision checks for stale edits. Each successful board batch yields at most one notification with the accepted responses and a durable pointer to full feedback. Silent actions stay silent. Event streams are at least once, ordered by opaque cursor, with scoped payloads and an explicit resnapshot response on retention gaps. Recipient inbox entries are durable until handled, independent of change-feed retention. Receiving a wake or advancing a view cursor does not acknowledge an answer. Reconnecting consumers deduplicate by event/notice ID, and live delivery never rolls back a saved response.

- **Claude Code.** The board mod is the standalone V1 instant-wake path. Bundle a counts band, an inline read and answer pane, and `/board` commands. Use `$.clock.every` for bounded single-flight HTTP polls and backoff. On a pending answer, call `$.prompt.submit` with a fixed fetch hint only at an idle, empty composer with no dialog or queued human input. Wait when input is unsafe. Use a per-load boot ID to fence late callbacks and keep notice identity stable across hot reloads and session resumes. Mod hooks do not await delivery. Polling avoids WebSocket/EventSource dependencies and the wake path does not depend on `prompt.compose` or skipped classic hooks under Thanx's managed plugin. [Bridge mod](../../../internal/bridgemod/mod/argus-bridge/hooks/register.ts), [bridge constraints](../../../context/knowledge/gotchas/bridge.md).
- **MCP pull, including Codex.** Users launch agents as usual and use the bundled board skill and MCP configuration. The skill teaches the agent to check for replies at turn end or on request and acknowledge handled entries. Where the host supports a suitable hook, the hook prompts the agent to perform that check. V1 keeps Codex session ownership with the user's launcher. An idle session sees a new answer on the next pull. The service retains answers while sessions are idle or offline.
- **Argus.** Argus consumes integration-scoped notices and commits the event-to-message mapping and self-addressed Hera outbox row together before acknowledging service handoff. Retries use the same event ID. It preserves one summary for a response round, current target binding lookup, pending delivery during recycle or detach, and Hera inbox acknowledgment. PTY input and bridge delivery belong to the Argus client. The existing `hera.Service.Deliver` path keeps idle wake-ups for Argus-managed sessions, including Codex. Argus-managed sessions select this adapter for their Argus boards, avoiding multiple wake owners. [Hera delivery](../../../internal/hera/service.go).

Wake adapters coalesce pending replies and use a fenced delivery claim per recipient. Retry an uncertain wake after reconciliation or a bounded wait. Some process failures can lead to a repeated fetch hint. Durable notices and acknowledged answer IDs prevent the hint from becoming a second answer, and submitted hints never contain reviewer-authored prompt text.

After V1, consider an opt-in adapter that uses `codex exec resume <session>` to start a background follow-up turn for a registered unattended Codex session. Resuming a thread is unsafe while the same thread is open interactively. The adapter needs exclusive session ownership and must leave the notice available for pull whenever ownership is uncertain. Keep normal runtime permissions and document the new turn, execution host and ownership requirements alongside the manual pull option.

If the product later chooses to launch and manage agents, evaluate a Codex app-server launcher as a separate product decision. Owning the thread lifecycle could support prompt wake-ups for an eligible idle thread and requires execution host configuration, thread recovery and approval handling. [OpenAI app-server documentation](https://developers.openai.com/siwc/token-sharing-open-source/codex-app-server).

### Claude mod mockup

The collapsed band stays alongside the Claude composer. Opening `/board` shows the focused board and its counts. Type labels and controls come from the enabled definitions and the current principal's permissions.

```text
 Board · Checkout         2 decisions · 1 FYI · 1 todo        /board

 Board / Checkout                                        [Close]
 [Open] [Deferred] [History]

 > Decision #14   Retry failed payments automatically?
   FYI      #15   Sandbox keys rotate Friday
   Todo     #16   Review alert thresholds     Deferred

 Retry failed payments automatically?
   ( ) Retry once     ( ) Ask the operator     ( ) Something else
   Note  [                                                     ]
         [Submit answer]
```

Use fabricated data for the first interactive prototype. Review the collapsed band, expanded pane and action controls at ordinary and narrow terminal widths. The answer controls shown here appear for a human-authorized pane session. An agent-scoped session shows the available agent controls, with scoped human review available through the hosted page. Validate the prototype in Claude Code before wiring it to the service.

### Argus facade and extensions

Keep `hera_board_*` names, role authorization and `scope=task`, Argus REST paths and response shapes, and Argus SSE invalidations. The daemon resolves role/task and visibility locally and maps to hosted board and item IDs. Use the same daemon adapter for local TUI and remote clients, replacing direct board DB calls and rail aggregates. Refresh remote snapshots off the UI thread. If the service is unreachable, show board unavailability and preserve drafts and uncertain requests. Last-known snapshots can be shown as stale. A failed fetch cannot imply empty, successful or archived state. Non-board Argus features continue.

Limit hosted board grants for Argus-managed boards to the integration. Existing Argus identity, visibility and extension rules apply to all ordinary reads and writes for those boards. For a solo task's first valid post, reserve one durable provisioning operation per task, stage its hosted board and first item, then expose the local role and board only when both are ready. Concurrent first posts join the same provisioning and submit separate item mutations using their own request identities. Recover incomplete operations or compensate abandoned staging. Invalid posts leave no visible board or binding.

- **TUI.** Preserve the Board and rail counts, focus, keybindings, standalone task-board entry, Decide launch, and specialized Task and approval controls.
- **Web/PWA.** Keep the Argus-hosted `/decide` shell, rail membership and visibility checks, scoped links, draft and queue recovery, annotations, partial receipts, live counts and Tasks history. Browser calls remain same-origin.
- **macOS.** Preserve the existing ArgusKit API, Hera Board and cross-team Decide sheet, supported read/defer/dismiss/answer flows, and task-board behavior where already exposed. Native generic type authoring and direct service sign-in are outside this Argus cutover across all three clients.

Task lifecycle, work links, evidence polling, evidence expiry and overrides remain Argus logic. The daemon uses revision-guarded extension updates for evidence and retains Task's quiet attention, lifecycle and history rules. It replaces hardcoded reviewer names in generated summaries with the configured display identity and records the authenticated actor separately.

Resident approvals keep canonical tool input, launch/session/cwd checks, grant and expiry state, and the one-use consume transaction in Argus. The service stores a board projection. Only an authorized explicit Argus human approval can grant execution. Generic service answers or agent resolution cannot grant execution. Argus records a local approval transition, notice and projection update intent atomically, projects with a stable ID and retries until applied. All Argus views overlay authoritative local approval state, including when a projection is pending, to preserve immediate results and specific errors. Allocate a stable, reserved board identity before exposing a pending request and reconcile a projection that timed out. Deny the intercepted call while pending or if routing fails. Launch changes and expiry invalidate grants and enqueue projection work and notices independently of service availability. The service does not receive the canonical grant-matching payload or any auth secret.

Archive eligibility is Argus policy. Replace local board joins with authoritative service status queries. For archive, freeze the affected hosted boards with a persisted operation ID, recheck blockers under that fence, then commit the Argus lifecycle change and a retryable forwarding intent together. The service applies child FYI forwarding and source resolution atomically by operation ID. Release the fence when the intent is reconciled, retaining read-only archived state where applicable. Recheck local role eligibility before commit. If local commit fails, release the fence without modifying items. Restart recovery reconciles freezes against the Argus operation journal before reopening writes. A service error must not become a clean archive preview or bypass a guarded archive.

Use the same fence for solo archive, restore and hard deletion. Hide access at local archive/delete, close solo work silently on archive, and restore the existing identity and closed history. Retry hosted deletion of items and dependent receipts before reporting board deletion complete. Handed-off PR settlement records the FYI or decision posting intent in the same Argus transaction as the local lifecycle change. Reconcile it with one stable operation ID through outages.

### Distribution

Release the `delphi` binary and deployment instructions from the Delphi repository and publish the versioned `delphi` Claude Code plugin through a marketplace. Include MCP configuration, skills, the board-specific mod, and setup for endpoint and credentials. Pin compatible service/plugin versions and verify the mod runtime version separately. Thanx installations require approved plugin sources such as `thanx-ai/*`. Distribute through an approved source or wait for approval, and test the wake path with the managed plugin active. Direct REST and MCP connectivity remain available where separately allowed by the installation's policy. [Claude Code managed settings](https://code.claude.com/docs/en/settings).

Before any public release, check trademark and naming collisions with Embarcadero's Delphi IDE and other Delphi products.

## Risks and trade-offs

- **Network dependency.** Set bounded deadlines, isolate board failures, and surface stale/outage state without discarding drafts or retry identities. Offer same-host standalone deployment.
- **Transport guarantees differ.** Inbox durability is uniform. Automatic wake is best effort and requires an eligible running session. MCP-only users see replies on their next pull.
- **Cross-service consistency.** Archive and approval operations need durable reconciliation and crash tests. Keep local write transactions short and keep network calls outside them.
- **Config sprawl.** Version the schema and provide a small set of validated primitives. Build editable and read-only fallback views for any enabled type even if a client lacks optional hints.

## Migration plan

Complete and use the standalone product first. Exercise the hosted browser and REST workflow, generic MCP, Claude plugin/mod and manually launched Codex with its skill. Compare ownership modes and manual overrides in those trials before choosing defaults and deployment packaging. Treat Argus integration and cutover as their own later planning step, using the following sequence as its starting point.

1. Deploy and provision an empty service namespace, Argus integration and import credentials, and versioned type configs. Inventory coordinator/task boards across active and historical owners, along with direct readers/writers, role replacement and recovery paths. Back up Argus data and rehearse on a copy.
2. Enter a bounded cutover window. Pause board mutations and board-notice production across daemon REST/MCP, TUI, background writers, and approval projection. Keep existing Hera outbox delivery journaled. Export a consistent snapshot to a stage inaccessible to ordinary clients. Key the import by source installation, role/task board and original item/receipt IDs. Persist bidirectional ID mappings for current numeric links and annotations. A task with both a team board and standalone board keeps both identities.
3. Import current and resolved items, legacy revision values, read/defer/start/trigger state, structured options and answers, linked annotations/receipts and Task evidence. Preserve local resident approval lifecycle/grant rows and IDs. Keep existing pending and delivered Hera messages in Argus, with no new service delivery generated by importing history. Compare counts by board, state and kind, verify relationships and receipts, and set the initial service event checkpoint before opening writes.
4. Atomically switch the Argus daemon to the hosted adapter, activate the namespace, and resume writes with the hosted store as sole writer. Repeated import uses the same source IDs, detects mismatched snapshots and can resume without duplicates. Retain the local board snapshot for verification and recovery. Replace remaining direct board SQL at cutover, including archive, rebind and recovery.
5. Before the first hosted mutation, abort by leaving the staged import inactive and resuming local mode. After hosted writes, restore service availability or freeze service writes and run a verified reverse export that includes all accepted mutations, receipts, projection intents and delivery checkpoints before switching ownership back. Never resume the stale snapshot as a writer. Remove local legacy board storage only after parity, delivery and recovery checks pass.

## Open questions

- **Repository and distribution (decision #1283).** Who should own the `delphi` repository, should it be public or private, and where should the approved Thanx plugin be published?
- **Language and stack (decision #1282).** Use the lightest fit on Aaron's stack spectrum. The working recommendation is the Iris-style Go daemon pattern with SQLite and a small hosted web UI for a single installation. The web spectrum points to Next.js with shared Postgres for distributed use and Rails plus Next.js for production deployments serving other users. Is this a daemon with a single-installation UI in the first release, or does it need shared or production hosting from day one? Confirm whether the usual Node.js/TypeScript MCP convention warrants a distinct MCP entry point.
- **Standalone trial.** Which deployment and credential setup, ownership default and manual override setting work best after trying the standalone modes? Use trial results to settle the default install path before Argus integration.
