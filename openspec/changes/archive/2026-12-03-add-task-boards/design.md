## Context

The board tables key ownership by coordinator role. Decide builds its navigation and access checks from the visible Hera rail. Human replies already commit a role-to-self notice with the board change, and `DeliverBoardNotices` routes it to the live binding. A solo board can reuse this storage and delivery if team role resolution, visibility, and lifecycle guard checks distinguish its binding from team membership.

## Goals / Non-goals

- Give standalone tasks a durable board with the same Decide controls, counts, and delivery as coordinator boards.
- Keep task boards out of the TUI, web, and macOS Hera team surfaces and preserve existing team privileges and transitions.
- Give the local TUI task view a board preview and a direct path to the full Decide page. Web uses `/decide`. **Follow-ups: macOS task-board panel parity and remote TUI task-board panel parity.** Task-to-task answer forwarding is outside this change.

## Decisions

### Store ownership on the orchestrator

Add a nullable unique solo owner task ID to the orchestrator row, with a task foreign key using delete cascade. A populated owner identifies a solo orchestrator. The stable owner key avoids collisions from duplicate or renamed task names and keeps historical ownership after the live binding ends. Task metadata is unsuitable because task archive clears it. The solo orchestrator gets a reserved internal name independent of the task's display name. Show the current task name from the task record.

The first valid `hera_board_post` from an active ordinary task with no team binding and no board creates the orchestrator, a coordinator-kind role, the binding, and the first item in a single serialized write transaction. Recheck the task and both kinds of bindings in that transaction. Keep failed posts side-effect-free and publish changes only after commit. Before creation, list returns an empty result and update/resolve return item-not-found. A task already on a team must use its existing board authorization. Explicit targets never bootstrap a solo board. The existing worker/freelance refusal text stays stable for `hera-remind-me`.

### Separate board and team role resolution

Team resolvers, name lookup for team mutations, and team read models exclude solo orchestrators, including explicit targets and worktree fallbacks. Audit direct consumers of coordinator-kind rows too, including join/move/rebind, spawn, plan, archive/revive, hierarchy, resident views, and task classification. Keep role-keyed board and delivery reads able to load the solo role. Only the exact owner task can use the solo binding. Team creation and admission keep their existing checks and do not see the solo binding as membership.

If the owner joins a team as a worker or freelancer, retain the solo board under the task. Team tools resolve the team as if the solo binding were absent. For board and inbox tools, preserve normal team resolution whenever a team binding exists. The owner can explicitly target the solo board with `scope=task` on the four board tools, `hera_inbox`, or `hera_mark_read`. That selector is mutually exclusive with an explicit orchestrator and never creates a board on a team-bound task. A board-only task defaults to its solo board and inbox. Born-bound worker spawn creates a fresh task, so it inherits no solo board.

### Promote the existing board with its owner

When `hera_new_orchestrator` succeeds for an eligible task with a solo board, promote the board's existing role and live binding to the real coordinator in the same transaction. For a new name, reclassify and rename the solo orchestrator. For an existing team that can accept a coordinator under current admission rules, move the same role and binding into the target and remove the now-empty solo orchestrator. Keep role and item IDs, resolution and deferral state, drafts, response receipts, and unread or pending notices. The same role ID lets an open Decide page keep its selection and queued drafts as the row moves from Tasks to the coordinator section. Clear solo lifecycle ownership as part of the promotion. Normal Hera coordinator lifecycle and permissions apply from commit onward.

Reuse the existing backend, role, name, and worktree admission checks. A rejected promotion leaves the solo board and target team unchanged. Serialize promotion with board updates and task archive. Existing solo doorbells must remain readable after promotion. Keep a task-scoped inbox alias for the promoted role, tied to the same task and live binding.

### Place the board in the task view

When the board is open in the expanded TUI task view, widen the existing right column and stack the board below the task's Git and GitHub area. Reuse the existing Git status, file explorer, and available PR information in the upper section. Preserve file browsing and diff access. Give the board most of the column height. When the board is open in full-screen focus mode, show just the board on the right beside the terminal. The persistent left task navigation remains governed by its existing independent setting.

Add a saved TUI display preference with three values: On demand, Expanded view, and Expanded and focus views. Default to Expanded view. The preference sets the initial visibility for tasks with a board. A discoverable, rebindable toggle overrides it for the current task across layout changes for the rest of the TUI session. An explicit open can show an empty board before the first post. A post arriving while a rail is closed updates the count without opening the rail, resizing the PTY, or stealing focus.

The status bar shows the current task's attention count whenever positive, including when the board is hidden. The board previews open items by kind, and a rebindable Decide action opens the task's board or the selected item. The board uses the shared Decide attention rules. When the window is too narrow for the expanded rail and a usable terminal, keep the attention count and Decide action available and restore the requested rail when space returns. The board and Git/Files focus targets follow the visible layout. Hiding a focused board returns focus to the terminal.

Share the terminal board component with Hera coordinator boards. In expanded layouts, the coordinator details occupy the upper part of the right column and the board goes below. The terminal mockup is the visual target. Draw rounded panel borders, gradient chips, a rotating selected-card border with a tinted cell ring, and a gradient context meter where context is available. Use Nerd Font pill caps with plain-cell caps as fallback. The closed-rail attention chip reads `◆ board N`. Expose task board actions without assigning the proposed default shortcuts. Responses continue through Decide.

### Keep Decide access and delivery on the existing paths

Append task-owned rows after the existing canonical coordinator projection. Preserve role ID as the navigation, draft, and write key. Add an owner discriminator and task display name to navigation and mixed item reads. Use task name then task ID for stable task ordering. Both responsive layouts show a Tasks heading when task boards exist. The same visibility predicate protects direct reads and mutations and feeds attention counts. Check active solo ownership on writes inside the same transaction so an archive racing a stale request cannot create a post-archive reply. Keep the existing session route allowlist and scope.

Retain the sender name “Aaron (board)” because it identifies who responded and where the response came from. Delivery keeps the existing idle-gated doorbell and durable notice outbox. For solo messages, point the doorbell to `hera_inbox scope=task` so it still opens the correct inbox after team admission. Keep full feedback and receipts under the existing role ID. Recover the board through the existing summary formatter, with owner-aware guidance and a lookup by exact task ID when the recovery path has no team role.

### Follow task archive, restore, and deletion

In the same transaction as task archive, archive the solo orchestrator and role, end its binding, close open decisions/actions/todos as dropped with a task-archive note, and close FYIs without forwarding. Preserve previous resolved items, receipts, and committed answers. Suspend pending solo notice delivery while the task is archived. Restoring the task restores the same empty board with its history and makes previously committed unread notices available again. It does not reopen dropped items. Hard deletion and pruning cascade through the solo orchestrator, role, bindings, notices, items, and dependent receipts. The solo binding alone does not make an otherwise eligible task ineligible for archive or prune.

Use the shared task archive write transaction for solo cleanup, including a task archived through a real team role. Exclude solo owners from checks that find sub-coordinators or forward their FYIs or block team archive because of team board work. Team archive predicates still apply to real team work.

## Risks / Trade-offs

- An owner who joins a team as a worker or freelancer can have two inboxes. Explicit task scope keeps existing team calls predictable and lets the solo doorbell identify its inbox.
- Promotion changes the board's navigation group while requests and drafts may still be active. Keep board identity stable and validate authorization against the current owner when processing requests.
- Some team readers bypass the standard rail store. Check raw query, cache, direct lookup, and lifecycle paths as well as each frontend's team views.
- Board changes and task lifecycle can race across requests. Serialize updates at the database boundary and exercise both orderings in tests.
- Archive closes open task commitments. Resolved history and earlier answers stay available on restore, while pending work must be posted again if it is still relevant.

## Migration plan

Add the nullable owner column and its unique index through the normal startup schema migration. Existing rows remain team orchestrators. No data backfill or additional service is needed. Roll back to a pre-change database backup if task boards have already been created and the daemon must be downgraded.

## Open questions

Approval covers the proposed default of showing an existing board in expanded view, with an opt-in to keep it visible in focus mode or show it on demand. The existing Git status and Files controls occupy the upper Git and GitHub section while the expanded board is open. The other defaults are first-post creation, dropping remaining work on task archive, and carrying the same board into Hera when the owner becomes a coordinator.
