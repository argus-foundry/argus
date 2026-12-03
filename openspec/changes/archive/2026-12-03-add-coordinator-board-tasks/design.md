## Context

The TUI board uses Left/Right in its existing hint row to navigate Decisions, FYIs, Actions, Todos and All. The SPA's Decide entry opens the shared board page, which has the four per-kind tabs and accepts item focus from the TUI. A Task-specific launch gives that focus precedence over the existing Decisions default. The Hera plan DAG gates worker starts. A board Task records the coordinator's assessment of a story, including work the coordinator handles directly and work that spans multiple plan nodes.

## Goals and non-goals

- Give Aaron a compact per-coordinator view of release candidates, work in progress and blockers.
- Restore the coordinator's work list from durable state after a fresh session, including work it has deferred.
- Give the TUI and web the same task state and evidence. See the proposal for the native macOS follow-up.

## Decisions

### Coordinator state and blocker reasons

Persist authored state with the item. Each story has a short subject and body for context or next steps.

| State | Meaning |
| --- | --- |
| `ready_to_release` | The coordinator has verified the story is eligible for its remaining release step. |
| `in_progress` | Work, review or verification is underway. |
| `blocked` | Progress is waiting on a named condition. |
| `pending` | The team intends to do the work and has yet to start it. |
| `deferred` | The coordinator deliberately set the work aside for later. |
| `done` | The coordinator confirms the story's intended outcome is complete. |

A blocked task requires one primary `blocker.kind` and a nonblank, single-line `blocker.detail` of up to 240 UTF-8 bytes. An update leaving blocked clears the blocker in the same write. Secondary dependencies can go in the body.

| Reason | Example detail |
| --- | --- |
| `aaron` | Aaron needs to approve rollout for the pilot account. |
| `external` | Vendor needs to provide the staging access grant. |
| `waiting_turn` | Starts after the API migration lands. |
| `stuck` | Repeated rollout attempts fail and the team has no verified workaround. |

Use Pending for planned work without a specific wait condition. Use Waiting its turn when a named predecessor, slot or sequence controls when work can start. Use Deferred when the coordinator intentionally parks it. A Task blocked on Aaron carries the blocker text in the task list. A separate Action or Decision can request his attention when he needs to act.

### Links and reconciled state

Accept one stable role or plan-node ID from the owning orchestrator and one optional canonical GitHub PR URL. A planned node keeps its link through materialization and exposes node and bound-role status when available. A missing, canceled or archived target remains identifiable with the available lifecycle status. For a task linked only to a worker or node, automatically track the PR recorded for that work when one appears. Preserve the last discovered URL for the same work link across temporary lookup failure or worker archive. An explicit PR URL takes precedence and clearing it returns the task to worker-derived tracking when applicable. A Task can link to an unassigned PR or remain entirely manual. Work spanning several PRs can use the release-controlling PR as its tracked link and record the others in the body.

| Condition | Display and outcome |
| --- | --- |
| Pending, Deferred or Blocked with any linked evidence | Keep the coordinator's state and blocker. Show changed evidence alongside it so the coordinator can reassess. |
| In progress with any linked evidence | Keep In progress. Show evidence such as worker failed, CI failed or PR merged. |
| Ready to release without a tracked PR | Use the coordinator's judgment. Show any linked worker evidence. |
| Ready to release with a tracked PR | Display Ready to release for a confirmed merge awaiting a separate release step, or for a fresh open non-draft PR with passing checks or an active no-CI override on its current head. Otherwise display In progress with the authored Ready to release state and the limiting evidence. |
| Coordinator requests Done | A task without a tracked PR closes on coordinator confirmation. A task with a tracked PR closes only with confirmed merged evidence for that exact link. Reject an open, closed-unmerged or unverified PR with the evidence and preserve the previous authored state. The coordinator can replace an obsolete PR link or clear its source link and retry. |
| Worker reports Done or PR merges | Refresh the evidence. Closing the story requires coordinator confirmation. |

Use effective state for grouping and counts. Keep worker, plan and PR evidence distinct from the story assessment. The coordinator decides what a failed worker or CI check means for the story and names the blocker if work cannot proceed. Ready to release conveys that the coordinator has cleared any review, deployment or other release criteria outside the tracked evidence.

Use the existing Hera role/plan store and the daemon's PR refresh cadence. Observe the exact PR identity, draft/open/merged/closed state and checks for the current head. Classify checks as passing, pending, failing, none or unknown. A failure takes precedence over pending and none supplies no passing evidence. Deduplicate lookups by PR, batch or bound concurrency, and keep network calls off TUI, REST request and SQLite transaction paths. Cache observations with check time and availability. A failed refresh or a snapshot older than five minutes is stale for an open PR and cannot satisfy readiness. A confirmed merge for an unchanged PR identity is terminal evidence. A refresh for an obsolete link or superseded observation cannot overwrite a newer one.

The coordinator explicitly sets `task.allow_no_ci` to true when it has verified that the project intentionally has no checks for this PR. The resulting authored state must be Ready to release and a successful, fresh observation must establish an open, non-draft PR with CI class `none` on its current head. Apply the validation to the same committed update as any change to the authored state or links. Reject true without this evidence. Persist the flag and bind the grant to that PR identity and head SHA. Read projections expose whether the grant currently applies as `task.evidence.no_ci_override_active`. Only a fresh, open, non-draft observation of the same PR/head with CI class `none` can activate the grant. Pending, failing, unknown or stale evidence, a draft or a closed PR cannot use it. A confirmed merge still follows the ordinary readiness rule.

An authored change away from Ready to release, an authored replacement or removal of either link, resolution, or explicit false clears the grant. A write may replace it in the same operation by supplying true and passing validation for the new state and tracked PR/head. A newly observed PR or head disables the previous grant without changing the authored revision. The coordinator can explicitly confirm a new eligible grant. While a stored grant is inactive, the expanded view shows its status and the reason.

### Board API and lifecycle

Extend `hera_board_post`, `hera_board_update`, `hera_board_list` and `hera_board_resolve` with `kind=task` and a task-only object. Coordinator writes supply `task.state`, `task.blocker`, `task.work_link` and `task.pr_url` as applicable. Omitted fields on update retain their values, except the automatic blocker clear on leaving Blocked. An explicit null clears a link. Validate the merged update atomically. Forbid conversion into or out of Task and reject task-only data on other kinds.

Use existing scoped REST board role and Decide reads. Return the same task object in REST and MCP lists with `task.effective_state`, `task.state_detail` and `task.evidence`. Evidence includes optional role/node status and availability, and PR state, draft flag, head SHA, CI state, observation timestamp and freshness. Add a `tasks` open count to the existing board count/navigation responses. Preserve existing attention counts and Decide CTA totals. Publish committed task edits and changed linked evidence through `hera.board_changed`. The TUI uses its board refresh and Decide uses its existing authenticated polling to pick up evidence and freshness changes. Evidence refresh does not advance the authored revision or emit human attention or completion mail. Reuse existing role scope and rail session visibility.

Complete a story with board resolve Done, using the PR rule above. A task abandoned or explicitly handed over can be resolved Dropped with a nonblank note naming the reason or new owner and item. Both outcomes leave the default list and remain available in role-scoped history with `include_resolved=true`. The web toggle opts into finished Tasks with `include_finished_tasks=true` on the existing scoped Decide item read. Reuse the stored resolution outcome, note and resolution revision timestamp. A coordinator who resumes a closed story posts a new item and can reference the old ID. Normal sub-coordinator archive refuses open Tasks, including Deferred, both before and inside the archive transaction. To transfer work, the receiving coordinator records it on its own board before the originating coordinator drops the local item.

### TUI and web

- Use Decisions, FYIs, Actions, Todos and Tasks in that order. Keep the same lower TUI pane, strip, and Left/Right behavior. Default to Decisions when populated, otherwise the first populated kind, and use Decisions on an empty board. Restore the remembered tab on ordinary return. Landing or jumping for human attention selects the exact item's kind tab even if Tasks is selected. Opening Decide from a selected Task focuses that coordinator and item.
- Show a compact row per task with subject, effective state, blocker reason and detail when blocked, and a short PR/CI signal if linked. Expand for body, full blocker text, authored/effective disagreement, and link evidence with freshness. Use text labels so color is optional. Group active rows by Ready to release, In progress, Blocked, Pending and Deferred, then by ascending ID. The Tasks count includes Deferred and excludes closed items.
- Show an active override as `No CI override` in the compact row and the expanded evidence. The expanded view also shows why a stored grant is inactive.
- Show finished is off by default in a fresh TUI session or web page. When enabled in Tasks, append a Finished section with Done and Dropped rows, newest resolution first and ascending ID on a tie. Rows show the outcome and expand to show the resolution note when supplied. The toggle leaves open counts, attention, drafts and reply-queue state alone. The TUI uses the rebindable `hera_board.show_finished` action, default `F`, in the focused Tasks tab. Update the hint row, keymap help, command palette and README Reference. Decide offers a focusable toggle with its pressed state announced.
- Keep Tasks inspection read-only on both human surfaces, including when Aaron is the blocker. TUI Enter expands without acknowledgment. The ordinary reply flow can open the coordinator composer with the item reference. Suppress clear/defer controls while Tasks is selected. The web supports visible tabs, keyboard focus and adjacent phone swipes, and omits Tasks from the Decide response queue. Existing human drafts survive tab changes.

### Recovery and guidance

Use the same role-scoped board summary for coordinator join/status and normal Hera recycle. Include a Tasks block in the resident coordinator's separate recycle seed and the coordinator's supervisor-restart recovery note. List up to 20 open tasks in display order with ID, subject, effective state and blocker detail when blocked. Give total and omitted counts and point to `hera_board_list(kind="task")` for the complete list, including Pending and Deferred, with an explicit read-error fallback. The summary reads durable task data and available cached evidence without waiting for GitHub or updating read state. Render subject and blocker detail as data.

Update coordinator spawn/reclaim orientation, board tool descriptions, and builtin Hera and Hera-remind-me guidance together. Board Todo means a story Aaron owns, including deciding later whether work goes next. Action still means a concrete step only Aaron can perform, with urgency controlled by its existing blocking flag. Decisions request a choice now. Tasks capture team-owned work at every stage. Keep existing Todo completion and trigger semantics and leave Things 3 separate.

## Risks and trade-offs

- PR or CI lookups may be unavailable. Show freshness and retain the coordinator's authored assessment while withholding evidence-based readiness.
- A coordinator can forget to close a completed story. Keep it visible with merged or worker-done evidence so the coordinator can settle it.
- Task refresh can race an authored update. Verify link identity and observation ordering before publishing refreshed evidence.
- Expanded details can grow long. Preserve the existing accordion and scroll behavior and keep the blocker category visible on compact rows.

## Migration plan

Expand the board kind constraint and add task metadata and observation storage without changing existing IDs, read states, approvals, annotations or response receipts. Keep prior Todos and their recorded outcomes intact. Treat a downgrade to a build without the new kind as a database compatibility boundary and use a pre-upgrade backup if a rollback is needed.
