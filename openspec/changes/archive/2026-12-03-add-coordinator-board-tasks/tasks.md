## 1. Board storage and coordinator tools

- [x] 1.1 Add migration and store tests for existing board IDs, revisions, approvals and response receipts, including reopening a migrated database.
- [x] 1.2 Add coordinator-owned task fields, including persisted no-CI grants bound to PR/head, validated lifecycle transitions and quiet history. Cover ownership, mixed-kind data, blocker changes, link replacement and Done/Dropped outcomes.
- [x] 1.3 Extend the existing board MCP tools and list filters. Cover update omission, explicit link clearing, coordinator scope, invalid no-CI grants and failed completion leaving the item unchanged.
- [x] 1.4 Add scoped role/plan and PR/CI evidence and the shared effective-state projection. Test current-head checks, missing links, stale/unavailable evidence, superseded refreshes, grant activation and invalidation, and a merge followed by explicit completion.

## 2. Recovery, archive and human attention

- [x] 2.1 Include the bounded Task summary in coordinator join, status, Hera recycle, resident recycle and supervisor-restart recovery. Test pending, deferred, overflow and read-error cases.
- [x] 2.2 Update coordinator orientation, board tool descriptions and builtin Hera and Hera-remind-me guidance for Tasks, Aaron-owned Todos and Action/Decision attention requests.
- [x] 2.3 Guard both normal sub-coordinator archive checks against open Tasks. Test a deferred task, an archive race and eligibility after settlement.
- [x] 2.4 Share quiet-task exclusion across badges, landing, resident auto-show and needs-input navigation. Test a task-only board and mixed task/action boards.

## 3. REST, TUI and web

- [x] 3.1 Add task fields, counts and evidence events to existing scoped reads. Support opt-in finished Tasks on the Decide read. Test rail visibility, quiet counts, outcomes and notes, mutation rejection and unchanged authored revisions on evidence refresh.
- [x] 3.2 Replace All with Tasks in the TUI strip, show state, no-CI override and evidence, and route jumps to the target item tab. Add the rebindable Show finished action with hint, Help, palette and README Reference updates. Exercise the event loop for history toggling, task inspection, narrow rendering and attention jumps from Tasks.
- [x] 3.3 Add read-only Tasks to the SPA board/Decide page with open and finished Task launch focus, no-CI evidence, an accessible Show finished toggle, existing refresh and narrow layouts. Test history outcomes and notes, draft preservation and exclusion from the submission queue, and bump the service worker version.
- [x] 3.4 Add `[board]` diagnostics for task operations and refresh results, including skipped/stale work without task body or blocker text. Document the quiet-attention and stale-evidence invariants in the relevant gotcha file.
  - [x] Web slice: log scoped Decide reads and history refusals, and document draft isolation and stale evidence rendering.
  - [x] TUI diagnostics and gotchas for history visibility, suppressed actions, quiet attention, and evidence expiry.

## 4. Verification and archive

- [x] 4.1 Run targeted tests, strict OpenSpec validation and `make pre-pr`.
- [x] 4.2 Archive the implemented change in the implementation PR. Verify the folder moved and all modified base requirements retain their scenarios.
