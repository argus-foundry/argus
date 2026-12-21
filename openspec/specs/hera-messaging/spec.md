# Hera Messaging

## Purpose

Hera Messaging is the role-addressed message bus beneath the Hera View (comparison area 9: messaging / doorbell surfacing). It persists messages between hera roles durably in SQLite and delivers them to a recipient's live agent pane via the SAME reliable, idle-gated notifier the `task_messages` path uses — no second delivery engine is introduced. This mirrors the plugin's `hera-delivery-receipt` capability.

This is a faithful capture of current native behavior. Each requirement cites `file:line`; native-vs-plugin differences carry a `NOTE:`.
## Requirements
### Requirement: Role-addressed durable message store with caps

The system SHALL persist hera messages addressed role→role, carrying a body, a one-line `tldr` subject, an optional `in_reply_to`, send timestamp, delivery stamp, and read state. It SHALL enforce three caps: body ≤ 64 KiB, recipient unread ≤ 500, and sender rolling 60-second rate ≤ 50 sends/min. It SHALL reject a self-send, a missing or too-long tldr, and a recipient role that is missing or archived. Storage is always durable regardless of delivery outcome.

Derived from: `internal/db/hera_messages.go:42` (`HeraMaxUnreadPerRole`=500, `HeraMaxSendsPerMinute`=50, window=1min), `internal/db/hera_messages.go:15` (body 64 KiB cap), `internal/db/hera_messages.go:80` (`SendHeraMessage` validation), `internal/mcp/hera.go:520` (error mapping in `toolHeraSend`).

#### Scenario: Body over 64 KiB is rejected

- **WHEN** a send carries a body larger than 64 KiB
- **THEN** the send fails with a body-too-large error and nothing is persisted

#### Scenario: Full inbox is rejected

- **WHEN** the recipient already holds 500 unread messages
- **THEN** the send fails with an inbox-full error

#### Scenario: Rate limit is enforced

- **WHEN** the sender has emitted 50 messages in the last minute
- **THEN** the next send fails with a rate-limited error

#### Scenario: Self-send and bad tldr are rejected

- **WHEN** a send targets the sender's own role, omits the tldr, or supplies a tldr over 120 characters
- **THEN** the send fails with the corresponding validation error

### Requirement: hera_send recipient resolution and defaults

The system SHALL, on `hera_send`, require a non-empty body and tldr. It SHALL resolve the recipient from an explicit `to` role name within the sender's orchestrator, or default it: a worker/freelance sender with no `to` defaults to the orchestrator's active coordinator; a coordinator sender MUST supply an explicit `to`. An unknown `to` role SHALL fail naming the orchestrator. On success it returns the new message id, the recipient name, and the delivery mode.

Derived from: `internal/mcp/hera.go:462` (`toolHeraSend`), `internal/mcp/hera.go:491` (recipient resolution + coordinator-must-supply-to).

#### Scenario: Worker defaults to the coordinator

- **WHEN** a worker calls hera_send with no `to`
- **THEN** the message is addressed to the orchestrator's active coordinator

#### Scenario: Coordinator must address explicitly

- **WHEN** a coordinator calls hera_send with no `to`
- **THEN** the call fails requiring an explicit recipient

### Requirement: Reliable doorbell delivery via the shared notifier

The system SHALL deliver a message to the recipient's live argus task by enqueueing a doorbell line through the existing `notify.Notifier` (`ReliableNotify`) — the single idle-gated, exactly-once pane-delivery implementation, the same one `task_messages` uses. The doorbell line carries the from-role name, message id, tldr, and a fetch hint telling the recipient to read the body with `hera_inbox`; it SHALL keep the `[hera from ` prefix. Delivery uses a per-message delivery id prefixed `hera:` so it never collides with `task_messages` delivery ids. Delivery is best-effort and never rolls back the stored message.

Derived from: `internal/hera/service.go:67` (`Send`), `internal/hera/service.go:105` (doorbell line), `internal/hera/service.go:186` (`heraDeliveryID` "hera:" prefix), `internal/hera/service.go:31` (`Notifier` = `notify.Notifier`).

#### Scenario: Live recipient gets a doorbell

- **WHEN** the recipient role holds a live binding
- **THEN** ReliableNotify enqueues a `[hera from <role>] msg #<id> — <tldr> · read: hera_inbox` doorbell to that task and the message is stamped idle_submit

#### Scenario: Delivery failure does not roll back storage

- **WHEN** the notifier fails or is nil
- **THEN** the message remains durably stored and the send still succeeds

### Requirement: Delivery-mode stamping for offline recipients

The system SHALL stamp a message's delivery mode at enqueue time: `idle_submit` when delivered to a live binding, `queued_no_binding` when the recipient has no live binding (durable, delivery deferred), and pending/skipped when no notifier is wired. A missing live binding is a soft-fail — the message is stored and no error is returned.

Derived from: `internal/hera/service.go:73` (nil-notifier skip), `internal/hera/service.go:79` (no-binding → `queued_no_binding`), `internal/hera/service.go:113` (`idle_submit` stamp).

#### Scenario: Offline recipient queues without error

- **WHEN** the recipient role has no live binding
- **THEN** the message is stamped queued_no_binding and the send returns successfully with no delivery

### Requirement: Reading or marking-read cancels pending doorbells

The system SHALL, on `hera_inbox`, return unread messages oldest-first AND cancel pending doorbell deliveries for them (reading implies the recipient saw the doorbell), then mark them read. `hera_inbox` SHALL accept an optional integer `timeout_seconds`: omitted or zero SHALL query immediately, while values from 1 through 120 SHALL block server-side until at least one unread message exists, the timeout elapses, or daemon shutdown cancels the wait. The wait SHALL perform a fast-path unread query before polling, SHALL use Hera's `read_at IS NULL` unread convention, and SHALL apply the same delivery-cancellation and read-acknowledgement behavior to messages returned after waiting. Negative values and values above 120 SHALL be rejected at the tool layer. `hera_mark_read` SHALL mark the supplied ids read for the caller's role and cancel their pending deliveries, returning the count flipped. Cancellation is per-message (delivery id `hera:<id>`), not task-scoped, mirroring `task_message_ack`. The claim-mode `hera_join` path SHALL count unread WITHOUT cancelling deliveries.

Derived from: `internal/hera/service.go` (`Inbox` cancels), `internal/hera/service.go` (`MarkRead`), `internal/hera/service.go` (`cancelDeliveries` per-message), `internal/mcp/hera.go` (`toolHeraInbox`), `internal/db/hera_messages.go` (`WaitForHeraInbox`), `internal/mcp/hera.go` (claim mode does not cancel).

#### Scenario: Inbox read cancels its doorbells

- **WHEN** the caller reads its inbox via hera_inbox
- **THEN** the returned messages' pending doorbell deliveries are cancelled and the messages are marked read

#### Scenario: Blocking inbox returns newly arrived mail

- **WHEN** the caller invokes `hera_inbox` with `timeout_seconds` from 1 through 120 and unread mail arrives before the deadline
- **THEN** the call returns that mail oldest-first, cancels its pending doorbells, and marks it read

#### Scenario: Blocking inbox fast path returns existing mail

- **WHEN** unread mail already exists before a blocking `hera_inbox` begins
- **THEN** the call returns immediately without waiting for the first polling interval

#### Scenario: Blocking inbox times out empty

- **WHEN** no unread mail arrives before `timeout_seconds` elapses
- **THEN** the call returns an empty-inbox result without an error

#### Scenario: Blocking inbox validates timeout bounds

- **WHEN** `timeout_seconds` is negative or greater than 120
- **THEN** the tool rejects the call before querying the inbox

#### Scenario: Daemon shutdown cancels blocking inbox

- **WHEN** daemon shutdown begins while `hera_inbox` is waiting
- **THEN** the wait returns promptly without delaying shutdown

#### Scenario: Mark-read flips and cancels by id

- **WHEN** hera_mark_read is called with specific ids
- **THEN** only those rows addressed to the caller are flipped read and their per-message doorbells cancelled, and the flipped count is returned

#### Scenario: Claim-mode join does not cancel

- **WHEN** a task claims its existing role via hera_join (no role_name)
- **THEN** the unread count is reported but no pending deliveries are cancelled

### Requirement: Doorbell threat-model boundary

The system MAY include user-controlled strings (from-role name and tldr) in the hera doorbell line, acceptable under the cooperative single-user local threat model. The system SHALL NOT add user-controllable strings to the stricter `task_messages` nudge line.

Derived from: `internal/hera/service.go:62` (security NOTE in `Send` doc).

#### Scenario: Hera doorbell carries user strings

- **WHEN** a hera doorbell is composed
- **THEN** it may embed the sender role name and tldr, unlike the task_messages nudge line which must not

### Requirement: hera_send auto-revives a dead recipient

The system SHALL, on `hera_send`, attempt a **dead-only** revive of the recipient's session before delivering the message, using `internal/hera.ReviveDeadRole`. That primitive shares `hera_revive`'s dead-session restart path (see `openspec/specs/hera-coordination/spec.md`'s "hera_revive coordinator PULL-revive of a bound role" requirement). A recipient whose session has no live process SHALL be restarted in place, resuming via `--session-id` when the task carries one. A recipient whose session is alive SHALL NOT be kicked, stopped, or restarted, regardless of whether it is idle, busy, blocked on a prompt, or a coordinator. The attempt SHALL report the `skipped_alive` outcome, because message delivery itself is what wakes a live idle agent. The attempt SHALL be made ONLY when all of: the caller's role kind is `coordinator`; the recipient was resolved via an explicit `to` argument (not the worker/freelance default-to-coordinator route); and the recipient's role id differs from the caller's own role id.

The attempt SHALL be soft-fail: it SHALL NOT block, delay meaningfully, or fail the message send under any outcome, including a recipient with no live binding, a binding-lookup error other than not-found, a revive error, or the underlying reviver not being configured. A recipient with no live binding is an expected, common case (a planned node, a role never spawned, or an ended role) and SHALL be skipped with at most an Info/Debug log. Any other lookup or revive error SHALL be skipped with a Warn log.

On a successful revive attempt, the `hera_send` tool response SHALL include a `- **revive**: <outcome>` line, rendered via the same outcome-to-message renderer `hera_revive` uses, in addition to the existing `message_id`/`to`/`delivery_mode` lines. The line SHALL be omitted when no revive attempt was made. A successful revive attempt SHALL be logged via the same `slog.Info("[hera] revive", ...)` line `hera_revive` emits.

#### Scenario: Dead recipient is restarted before the message is delivered

- **WHEN** a coordinator calls `hera_send` with an explicit `to` naming a different role whose session has no live process
- **THEN** the recipient's session is restarted in place before the send, the tool response includes `- **revive**: ` describing the restart, and the message is still delivered

#### Scenario: Live idle recipient is never kicked

- **WHEN** a coordinator calls `hera_send` with an explicit `to` naming a role whose session is alive, idle, and not parked at a prompt (for example a worker between turns, or one waiting on a background job)
- **THEN** the session is not stopped, kicked, or restarted; the tool response reports `skipped_alive`; and the message is delivered to the live session, which wakes it

#### Scenario: Busy, blocked, or live-coordinator recipient is left untouched and the send still succeeds

- **WHEN** a coordinator calls `hera_send` with an explicit `to` naming a role that is alive and actively working, alive and blocked on a prompt, or itself a live coordinator
- **THEN** no restart or kick is attempted, the tool response reports `skipped_alive`, and the message is delivered exactly as it would be without the auto-revive attempt

#### Scenario: Recipient with no live binding does not block the send

- **WHEN** a coordinator calls `hera_send` with an explicit `to` naming a role that has never been spawned, is only a planned node, or has ended
- **THEN** the auto-revive attempt is skipped silently (no more than an Info/Debug log), no `- **revive**:` line appears in the response, and the message is still stored and delivery is still attempted exactly as `hera_send` already behaves today

#### Scenario: A revive lookup or call error does not block the send

- **WHEN** the recipient's live-binding lookup fails with an error other than not-found, or the revive call itself returns an error
- **THEN** a Warn is logged, no `- **revive**:` line appears in the response, and the message send proceeds and succeeds or fails purely on its own existing merits

#### Scenario: Reviver not configured does not block the send

- **WHEN** the daemon has not wired a reviver (`s.heraRevive` is nil)
- **THEN** the auto-revive attempt is skipped entirely with no error, no `- **revive**:` line appears in the response, and `hera_send` behaves exactly as it does without auto-revive

#### Scenario: Worker/freelance default-route sends never trigger auto-revive

- **WHEN** a worker or freelance sender calls `hera_send` with no explicit `to` (defaulting to the orchestrator's active coordinator)
- **THEN** no auto-revive attempt is made regardless of the coordinator's session state, and the send proceeds exactly as it does without auto-revive

#### Scenario: A coordinator's self-send never triggers auto-revive

- **WHEN** a coordinator calls `hera_send` with an explicit `to` that resolves to its own calling role
- **THEN** no auto-revive attempt is made, and the call fails with the existing self-send validation error

### Requirement: Bridge doorbells retain inbox acknowledgment

Hera doorbells SHALL use the shared bridge delivery route when eligible and SHALL retain the hera: delivery-ID namespace, durable message storage and enqueue-time delivery-mode stamping. hera_inbox and hera_mark_read SHALL cancel queued or claimed delivery before submission exactly as they cancel PTY delivery. Bridge acknowledgment SHALL acknowledge notification transport only and SHALL NOT mark durable Hera messages read.

#### Scenario: Inbox cancels bridge claim

- **WHEN** hera_inbox returns a message whose doorbell is claimed but not authorized
- **THEN** the claim cannot subsequently authorize a prompt and the message is marked read

### Requirement: Paged read-only task history

The store SHALL provide a cursor-paged, id-ordered, read-only history of messages addressed to a task's roles, including ended bindings.

#### Scenario: Stable paging with identical timestamps

- **WHEN** messages share a `sent_at`
- **THEN** pages are ordered and cursored by id without gaps or repeats

### Requirement: Mail for permanently gone roles is cleared

Unread messages addressed to a role SHALL be marked read when that role's last live binding ends for a terminal reason (`user_deleted`, `argus_deleted`, `task_missing`, or `moved`), so mail for a role that can never read it does not accumulate. A binding that ends for a non-terminal reason (for example `hera_rebind`, `reparented`, or a materialize failure) SHALL leave the role's mail unread, because a role-addressed message waits for a later binding. A role that holds a live binding SHALL keep its mail. At daemon startup the system SHALL idempotently apply the same rule to existing data: unread mail for any role with no live binding that is nuked, or whose most recent binding ended terminally, is marked read; roles that were never bound are untouched.

#### Scenario: Terminal binding end clears unread mail

- **WHEN** a worker's only binding ends with reason `user_deleted`
- **THEN** every unread message addressed to that role is marked read

#### Scenario: Non-terminal end keeps mail

- **WHEN** a binding ends with reason `hera_rebind`
- **THEN** unread messages addressed to the role stay unread

#### Scenario: Role with a live binding keeps mail

- **WHEN** the startup sweep runs while a role holds a live binding
- **THEN** its unread mail stays unread

#### Scenario: Startup sweep is idempotent and spares unbound roles

- **WHEN** the daemon starts with unread mail on a role whose last binding ended `user_deleted` and on a role that was never bound
- **THEN** only the first role's mail is marked read, and a second sweep changes nothing

### Requirement: System notices carry an argus sender label

A self-addressed hera message whose body starts with `[argus] ` is a daemon system notice. Every surface that renders a hera message's sender (`hera_inbox`, `hera_get_messages`, the TUI inbox viewer, and the REST message list) SHALL label it `argus`. Other self-addressed messages SHALL keep the `Aaron (board)` label. The daemon SHALL insert system notices through the same validation as ordinary hera messages (body and tldr caps, inbox-full cap, active-recipient check), except that a self-addressed sender is allowed and the body must start with `[argus] `.

#### Scenario: Argus notice sender label

- **WHEN** a coordinator reads a self-addressed message whose body starts with `[argus] `
- **THEN** the sender is shown as `argus`

#### Scenario: Board notices keep their label

- **WHEN** a coordinator reads a self-addressed board notice whose body does not start with `[argus] `
- **THEN** the sender is shown as `Aaron (board)`

#### Scenario: System notice insert enforces caps

- **WHEN** the daemon inserts a system notice for an archived role, with an empty tldr, or with a body lacking the `[argus] ` prefix
- **THEN** the insert is rejected and nothing is stored

### Requirement: Decide reply images accompany Hera board notices

Argus SHALL persist each Decide reply image's board, item, receipt principal and action, attachment ID and position atomically with the Hera notice. Authorized `hera_inbox` and `hera_get_messages` reads SHALL return images in receipt order as MCP image blocks with adjacent text identifying the message and item, original media type and byte size. Argus SHALL use Takk's agent representation, including the original when it already fits.

#### Scenario: Agent reads a decision, FYI or work-item reply

- **WHEN** Takk delivers Decide feedback with images for a role's board
- **THEN** Argus SHALL store the references with the relayed reply and SHALL retain them across notice retries and restarts
- **AND** both Hera body-reading tools SHALL include the image blocks for readers authorized to see those messages

#### Scenario: An image is unavailable

- **WHEN** Takk cannot supply a referenced image, including after redaction
- **THEN** the tool SHALL report the image as unavailable in text and continue returning the message and other available images

#### Scenario: A client shows the notification or history as text

- **WHEN** a message with images reaches the PTY or bridge doorbell, TUI inbox history or the REST message history consumed by macOS
- **THEN** it SHALL include a text attachment marker
- **AND** history reads SHALL preserve unread state

#### Scenario: Archiving forwards a board reply

- **WHEN** an archive forwards an unread board reply to a coordinator
- **THEN** the resulting digest SHALL identify the attachment and carry its references so the coordinator receives the same images through Hera MCP

#### Scenario: An agent recovers a shortened reply

- **WHEN** an authorized client requests a full feedback receipt through the Argus REST endpoint
- **THEN** the receipt SHALL include the metadata for any images still available in Takk

