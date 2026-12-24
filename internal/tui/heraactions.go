package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/apiclient"
	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/db"
	herasvc "github.com/argus-foundry/argus/internal/hera"
	"github.com/argus-foundry/argus/internal/lastexchange"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/modal"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// heraGoSafe runs fn in a new detached goroutine, recovering and logging any
// panic instead of letting it crash the whole TUI process. Detached
// goroutines (nothing awaits them, no QueueUpdateDraw at the end) have no
// other panic backstop: the main goroutine's recover in cmd/argus/main.go
// only covers its OWN stack, and a panic here would kill the process with no
// diagnostic surfaced anywhere the operator would see it in time. label
// identifies the call site in the log.
func heraGoSafe(label string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				uxlog.Log("[hera-view] PANIC in %s: %v\n%s", label, r, debug.Stack())
			}
		}()
		fn()
	}()
}

// heraactions.go owns the App side of the M6c Hera-view mutation keyset: the
// modal / confirm / refresh orchestration that the rail's key handler triggers
// via HeraPage's OnXxx callbacks. The actual DB writes live in hera.Ops
// (thin adapters over M1 store methods) and the worker spawn reuses the shared
// agent.SpawnHeraWorker primitive — this file adds no orchestration logic of
// its own beyond UI flow and target resolution. Every handler runs on the tview
// main thread; the only slow op (spawn) is dispatched to a goroutine.

// heraRefresh rebuilds the rail immediately after a mutation and repaints.
// HeraPage.Refresh() (called below) always forces the rebuild — it
// invalidates doRefresh's change-detection gate itself before flushing, so a
// mutation just written through a.db (invisible to the tick's OWN next
// PRAGMA data_version read — SQLite's documented same-connection blind spot,
// see design.md Decision 5) is never silently missed here or on the tick
// immediately following.
//
// invalidateTasksChangeGate does the SAME for the separate plain-task-list
// gate (add-tasks-fetch-dirty-check): several hera mutations that funnel
// through this single choke point (heraNukeRole/heraDoCascadeNuke/
// heraNukeArchivedRole's a.db.SetStatus/SetArchived, heraStatusStep's
// RollHeraWorkerToReview/ClearHeraReadyToClose) write the plain `tasks` table
// through the SAME a.db handle refreshTasksWithIDs's gate reads DataVersion
// from — without this, the next periodic tick could wrongly believe nothing
// changed and keep showing the task's pre-mutation status/archived state.
func (a *App) heraRefresh() {
	a.invalidateTasksChangeGate()
	a.heraPage.Refresh()
	a.forceRedraw("hera mutation")
}

// heraSpawnWorker opens a prompt input modal for a new worker under the selected
// orchestrator's coordinator, then spawns it via the shared primitive.
func (a *App) heraSpawnWorker(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	orch := sel.Orch
	coordTaskID := sel.CoordTaskID()
	if orch == nil || coordTaskID == "" {
		uxlog.Log("[hera-view] spawn: no live coordinator for selection — ignored")
		a.statusbar.SetError("Spawn worker: orchestrator has no live coordinator")
		return
	}
	// Resolve the project from the coordinator's OWN task row (authoritative —
	// matches the MCP arm's resolution, never trusts role.ArgusProject).
	project := ""
	if ct, err := a.db.Get(coordTaskID); err == nil && ct != nil {
		project = ct.Project
	}
	if project == "" {
		uxlog.Log("[hera-view] spawn: coordinator task %s has no project — ignored", coordTaskID)
		a.statusbar.SetError("Spawn worker: coordinator task has no project")
		return
	}
	orchID, orchName := orch.ID, orch.Name
	coordName := heraCoordRoleName(orch)
	// BUG-005: spawn from the FULL new-task modal (project/branch/backend/model/
	// prompt), project defaulting to the coordinator's. On submit, spawn a
	// born-bound worker under the current coordinator via the shared primitive.
	a.openHeraNewTaskForm(fmt.Sprintf(" Spawn worker under %s ", orchName), project, false, func(task *model.Task, name string) {
		a.heraDoSpawnWorker(orchID, orchName, coordName, name, task)
	})
}

// heraSpawnName resolves the name for a hera worker/coordinator spawn: the
// user-entered name (from the modal's optional name field) when non-blank, else
// the prompt-derived slug. Shared by the rail `w` and `n` handlers so an explicit
// name overrides the auto-derived one while a blank field reproduces the prior
// (prompt-derived) behavior exactly.
func heraSpawnName(entered, prompt string) string {
	if entered != "" {
		return entered
	}
	return agent.DeriveHeraWorkerName(prompt)
}

// heraCoordRoleName returns the orchestrator's coordinator role name (for the
// worker orientation prefix), or "coordinator" as a fallback.
func heraCoordRoleName(o *hera.OrchView) string {
	for i := range o.Roles {
		if o.Roles[i].Kind == db.HeraKindCoordinator {
			return o.Roles[i].Name
		}
	}
	return "coordinator"
}

// heraDoSpawnWorker runs the transactional spawn off the main thread (worktree +
// session creation can take a second), then refreshes on the main thread. The
// task carries the new-task form's project/branch/backend/model/prompt.
func (a *App) heraDoSpawnWorker(orchID int64, orchName, coordName, name string, task *model.Task) {
	d, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	prompt := task.Prompt
	baseName := heraSpawnName(name, prompt)
	uxlog.Log("[hera-view] spawn worker: orch=%d (%s) project=%s name=%s", orchID, orchName, task.Project, baseName)
	go func() {
		res, err := agent.SpawnHeraWorker(d, a.runner, agent.HeraWorkerSpawnInput{
			OrchestratorID: orchID,
			BaseName:       baseName,
			TaskPrompt:     agent.HeraWorkerOrientation(orchName, coordName) + "\n\n---\n\n" + prompt,
			RolePrompt:     prompt,
			Project:        task.Project,
			Branch:         task.Branch,
			Backend:        task.Backend,
			Model:          task.Model,
			Archetype:      task.Archetype,
			Profile:        task.Profile,
		})
		a.tapp.QueueUpdateDraw(func() {
			if err != nil {
				uxlog.Log("[hera-view] spawn worker failed: %v", err)
				a.statusbar.SetError("Spawn worker failed: " + err.Error())
				return
			}
			a.recentStarts[res.Task.ID] = a.nowFn()
			uxlog.Log("[hera-view] spawn worker ok: role=%s task=%s", res.Role.Name, res.Task.ID)
			a.heraRefresh()
		})
	}()
}

// --- `n` new root coordinator (BUG-006) -------------------------------------

// heraNewCoordinator opens the full new-task modal (independent of the current
// selection) to create a NEW top-level orchestrator + coordinator. The project
// defaults to the current selection's coordinator project when resolvable, else
// the last-selected Tasks-tab project.
func (a *App) heraNewCoordinator(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	project := a.tasklist.SelectedProject()
	if ct := sel.CoordTaskID(); ct != "" {
		if t, err := a.db.Get(ct); err == nil && t != nil && t.Project != "" {
			project = t.Project
		}
	}
	a.openHeraNewTaskForm(" New coordinator ", project, true, func(task *model.Task, name string) {
		a.heraDoNewCoordinator(name, task)
	})
}

// heraDoNewCoordinator runs the transactional root-coordinator spawn off the
// main thread, then refreshes. When name is non-blank it names the new
// orchestrator (the rail label); TaskName is left "" so SpawnHeraCoordinator
// derives the task/branch name from it (coordName + "-" + the de-collided
// orchestrator name — never the bare orchestrator name alone, which would
// collide with a later worker's namespaced branch under the same
// orchestrator; fix-coordinator-branch-namespace-collision). Blank derives
// the orchestrator base name from the prompt and de-collides as before. The
// coordinator role is always named "coord".
func (a *App) heraDoNewCoordinator(name string, task *model.Task) {
	d, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	prompt := task.Prompt
	base := heraSpawnName(name, prompt)
	uxlog.Log("[hera-view] new coordinator: base=%s project=%s", base, task.Project)
	// Show the pending row, select it and focus the coordinator pane (LAUNCH
	// banner) BEFORE the slow create starts (instant-launch-new-coordinator).
	pendingID := a.heraPage.AddPendingCoordinator(base, task.Project)
	a.forceRedraw("hera new coordinator pending")
	spawn := a.spawnHeraCoordinatorFn
	if spawn == nil {
		spawn = func(d *db.DB, r agent.SessionProvider, in agent.HeraCoordinatorSpawnInput) (*agent.HeraCoordinatorSpawnResult, error) {
			return agent.SpawnHeraCoordinator(d, r, in)
		}
	}
	go func() {
		res, err := spawn(d, a.runner, agent.HeraCoordinatorSpawnInput{
			OrchestratorBaseName: base,
			CoordRoleName:        "coord",
			RolePrompt:           prompt,
			Project:              task.Project,
			Branch:               task.Branch,
			Backend:              task.Backend,
			Account:              task.Account,
			Model:                task.Model,
		})
		a.tapp.QueueUpdateDraw(func() {
			if err != nil {
				uxlog.Log("[hera-view] new coordinator failed: %v", err)
				a.statusbar.SetError("New coordinator failed: " + err.Error())
				a.invalidateTasksChangeGate()
				a.heraPage.ResolvePendingCoordinator(pendingID, 0)
				a.forceRedraw("hera new coordinator failed")
				return
			}
			a.recentStarts[res.Task.ID] = a.nowFn()
			if res.StartPending {
				uxlog.Log("[hera-view] new coordinator start unconfirmed: orch=%s role=%s task=%s", res.Orchestrator.Name, res.Role.Name, res.Task.ID)
				a.statusbar.SetInfo("Coordinator created; session start not yet confirmed")
			} else {
				uxlog.Log("[hera-view] new coordinator ok: orch=%s role=%s task=%s", res.Orchestrator.Name, res.Role.Name, res.Task.ID)
			}
			a.invalidateTasksChangeGate()
			a.heraPage.ResolvePendingCoordinator(pendingID, res.Orchestrator.ID)
			a.forceRedraw("hera new coordinator done")
		})
	}()
}

// heraOpenRename opens the input modal pre-filled with the selected row's name.
func (a *App) heraOpenRename(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	var title, current string
	switch {
	case sel.Role != nil:
		title, current = "Rename role", sel.Role.Name
	case sel.Orch != nil:
		title, current = "Rename orchestrator", sel.Orch.Name
	default:
		return
	}
	a.openHeraInput(title, current, func(newName string) {
		if err := a.heraOps.Rename(sel, newName); err != nil {
			if errors.Is(err, db.ErrHeraNameConflict) {
				a.statusbar.SetError("Rename failed: name already in use")
			} else {
				a.statusbar.SetError("Rename failed: " + err.Error())
			}
			return
		}
		a.heraRefresh()
	})
}

// heraHide is the `a` key: Tier-1 HIDE/unhide of the selected WORKER (BUG-022).
// Hiding archives the role row so it nests in its PARENT coordinator's "Archive
// (N)" expando; the worktree stays ALIVE and it is a reversible toggle
// (pressing `a` on a hidden worker unhides it exactly), so there is NO
// confirmation. Hide applies to workers / sub-coordinators only – on a
// top-level coordinator or orchestrator header (no parent archive to nest
// under) it surfaces feedback and is a no-op. A sub-coordinator rendered as a
// bridging worker row is worker-kind, so it hides through this same path; its
// whole subtree collapses into the parent's Archive expando (Q3 – see rail.go
// appendOrchWorkers), structure retained.
//
// On the HIDE direction only (add-hera-accept-lifecycle), the role's live
// agent session is ALSO stopped (backgrounded, mirroring
// heraReclaimAndArchiveTask's own session-stop pattern) – freeing its memory
// is a nice-to-have follow-through of the operator's choice to hide, never a
// requirement of Hera task completion itself, which stays a wholly separate
// concern. The UN-HIDE direction never touches any session. Either direction
// never touches the worktree or branch.
//
// Q2 (LOCKED): HIDE is RAIL-ONLY – it archives the hera ROLE row only and does
// NOT db.SetArchived the bound argus task. The worker's argus task row stays
// untouched and still shows in the Tasks tab; only NUKE (Ctrl+D/C) archives
// the task + reclaims the worktree. Un-hide just clears archived_at and the
// rail row returns exactly.
func (a *App) heraHide(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	r := sel.Role
	if r == nil || r.Kind != db.HeraKindWorker {
		a.statusbar.SetError("Hide applies to workers and sub-coordinators")
		return
	}
	archived, err := a.heraOps.ArchiveToggle(sel)
	if err != nil {
		a.statusbar.SetError("Hide failed: " + err.Error())
		return
	}
	if archived && r.TaskID != "" && a.runner.HasSession(r.TaskID) {
		taskID := r.TaskID
		heraGoSafe("hide: stop session "+taskID, func() {
			if sErr := a.runner.Stop(taskID); sErr != nil {
				uxlog.Log("[hera-view] hide: stop session failed task=%s: %v", taskID, sErr)
			}
		})
	}
	a.heraRefresh()
}

// heraPinToggle pins/unpins the selected row immediately (no confirm).
func (a *App) heraPinToggle(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	if err := a.heraOps.PinToggle(sel); err != nil {
		a.statusbar.SetError("Pin failed: " + err.Error())
		return
	}
	a.heraRefresh()
}

// heraStatusStep advances/reverts the selected role's status (no confirm).
func (a *App) heraStatusStep(sel hera.Selection, dir int) {
	if a.heraOps == nil {
		return
	}
	if sel.StatusRole() == nil {
		return // empty selection, or a header over a coordinator-less orchestrator
	}
	if err := a.heraOps.StepStatus(sel, dir); err != nil {
		a.statusbar.SetError("Status step failed: " + err.Error())
		return
	}
	a.heraRefresh()
}

// heraKanbanStep is the `m`/`M` key (add-hera-kanban-status): cycles the
// SELECTED TOP-LEVEL coordinator's independent kanban status, wrapping.
// Wholly separate from heraStatusStep (a role's hera_role_status, s/S): the
// gate here is Selection.KanbanTarget(), which resolves nil for a role
// selection, an empty rail, or a nested/bridged orchestrator header — none of
// those are a top-level coordinator's own header row.
func (a *App) heraKanbanStep(sel hera.Selection, dir int) {
	if a.heraOps == nil {
		return
	}
	if sel.KanbanTarget() == nil {
		return // empty selection, a role, or a non-top-level orchestrator header
	}
	if err := a.heraOps.KanbanStep(sel, dir); err != nil {
		a.statusbar.SetError("Kanban step failed: " + err.Error())
		return
	}
	a.heraRefresh()
}

// heraOpenDelete is the `Ctrl+D` key: Tier-2 NUKE of the selected role or
// orchestrator (BUG-022). Nuke NEVER hard-deletes a DB row: it stamps the hera
// rows NUKED (nuked_at, so they leave the rail ENTIRELY — not shown in any
// archive) and reclaims only the real resources — it stops the session and
// removes the worktree + local AND remote branch, and ARCHIVES the bound argus
// task. The role/orchestrator rows, the role's inbox, and the task all survive
// in the DB (recover by re-spinning a fresh worktree). The difference from the
// `a` HIDE key: `a` archives but KEEPS the worktree/session alive and stays
// visible in the parent's archive expando (reversible); `Ctrl+D` removes the row
// from the rail and reclaims the worktree/session.
//
// A coordinator / orchestrator HEADER selection — like a nested-bridge worker row
// — cascades the FULL subtree rooted at it: this orchestrator, every nested
// sub-coordinator, and all their agents are nuked + their worktrees reclaimed,
// preserving any task bound live OUTSIDE the subtree (multi-binding safety — that
// task is left fully alone, not archived, worktree kept).
func (a *App) heraOpenDelete(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	switch {
	case sel.Role != nil && sel.BridgeChildOrchID != 0:
		// The selected row bridges a nested sub-team — Ctrl+D tears down the whole
		// subtree (the child orchestrator and every orchestrator nested beneath
		// it), confirm-gated with a destructive warning that enumerates how many
		// orchestrators / agents / worktrees go away.
		a.heraCascadeNukeFrom(sel.BridgeChildOrchID)
	case sel.Role != nil:
		r := sel.Role
		if r.Live && a.heraTaskSolelyBoundTo(r) {
			// Sole binding → reclaim the worktree and archive the task too. This
			// is the ONE nuke path the merge-safety review popup covers
			// (add-merge-safety-review): classify Tier A off the UI thread, then
			// open the popup with this task as its sole candidate, in place of
			// the plain confirm below.
			a.heraOpenSingleNukeReview(r)
			return
		}
		msg := "Removes the role from the rail and ends its binding (row retained for DB recovery)"
		if r.Live {
			// Multi-bound task → preserve it (archiving/reclaiming it would strand the
			// SAME task's binding in another orchestrator — violates isolation).
			msg = "Removes this role from the rail + ends its binding; the task stays (it is bound elsewhere)"
		}
		a.openHeraConfirm("Nuke role "+r.Name+"?", msg+".", func() {
			a.heraNukeRole(r)
		})
	case sel.Orch != nil:
		// A coordinator / orchestrator HEADER nuke runs the SAME full-subtree
		// cascade as a nested-bridge worker row — it tears down this coordinator,
		// its agents, AND every nested sub-coordinator + their agents (stopping
		// sessions, reclaiming worktrees+branches, removing them from the rail).
		a.heraCascadeNukeFrom(sel.Orch.ID)
	}
}

// heraTaskSolelyBoundTo reports whether the role's bound task has exactly one
// live binding (this role's) — i.e. destroying the task is safe and won't end
// another orchestrator's binding to the same task (multi-binding isolation).
func (a *App) heraTaskSolelyBoundTo(r *hera.RoleView) bool {
	d, ok := a.db.(*db.DB)
	if !ok || r.TaskID == "" {
		return false
	}
	live, err := d.ListHeraLiveBindingsByTask(r.TaskID)
	if err != nil {
		return false // err on the side of preserving the task
	}
	return len(live) == 1
}

// heraNukeRole NUKES a role (NO hard delete). When the role's task is solely
// bound to this role, the App reclaims the real resources — stop session + remove
// worktree + branch — and ARCHIVES the task row (heraReclaimAndArchiveTask). Then
// Ops.NukeRole ends the role's binding + stamps the role row NUKED (nuked_at), so
// it leaves the rail entirely. When the task is bound under MULTIPLE orchestrators
// it is PRESERVED (left fully alone, worktree kept) — only this role's row is
// nuked + its binding ended; the other orchestrator's binding to the SAME task is
// untouched. Zero hard deletes: the role row, its inbox, and the task all survive.
//
// The solely-bound DECISION is made first (it needs the binding still live to
// count correctly), but NukeRole's binding-end runs BEFORE heraReclaimAndArchiveTask
// is actually invoked — not after, as the reclaim's own async prune step
// (heraPruneReclaimedTask) re-verifies no-live-hera-binding at delete time, and
// starting that goroutine while this role's binding is still live races it: on a
// sufficiently loaded scheduler the prune's read can win, observe the
// not-yet-ended binding, and skip the delete for good (nothing in a bare TUI/test
// process retries it — only the daemon's periodic reconciliation sweep would).
func (a *App) heraNukeRole(r *hera.RoleView) {
	if r.TaskID != "" && a.graduationPendingEscape(r.TaskID, "nuke", false, func() { a.heraNukeRole(r) }) {
		return
	}
	reclaim := r.Live && r.TaskID != "" && a.heraTaskSolelyBoundTo(r)
	if err := a.heraOps.NukeRole(r); err != nil {
		a.statusbar.SetError("Nuke role failed: " + err.Error())
	} else if reclaim {
		a.heraReclaimAndArchiveTask(r.TaskID)
	}
	a.heraRefresh()
}

// heraReclaimAndArchiveTask reclaims a task's REAL resources and archives its row
// — the nuke teardown for a task whose live bindings are all within the subtree
// (or sole-bound to a single nuked role). It stops the session, removes the
// worktree + LOCAL and REMOTE branch (background — git is slow), and ARCHIVES the
// task row (db.SetArchived, NEVER db.Delete). The task survives in the Archive
// section as history; only the worktree directory + git branch are reclaimed.
// Returns whether a worktree-removal was kicked off (for the prune count/log).
//
// If the task is currently in_review, its status is ALSO advanced to complete
// — this is what makes an archived Hera task reachable by PruneCompleted, which
// only ever looks at status=complete rows. The gate is an exact-status check
// (in_review only), mirroring RollHeraWorkerToReview's own never-clobber-active-
// work invariant one step later in the chain: a task still pending or
// in_progress at archive time (e.g. an operator force-nuking a live,
// still-working role) is archived with its status left untouched AT THAT
// INSTANT, never forced to complete synchronously. The check reads the task's
// OWN status column, so it applies identically regardless of which hera role
// kind (coordinator/worker/freelance) is being reclaimed — RollHeraWorkerToReview
// itself is worker-kind only, but a task can reach in_review by that path, a
// coordinator's own workflow, or a human hand-set value, and all three are
// equally "resting, safe to complete" once an operator has chosen to
// nuke/reclaim it.
//
// A task that IS in_progress (actively live) at this instant is a different
// story: its OWN session stop below (heraGoSafe) fires next, and that stop's
// eventual exit must still land the task at complete once observed — not get
// permanently stranded at in_review by handleSessionExitUI's ordinary
// crash/stop/fast-fail rule, which has no way to tell a deliberate, terminal
// reclaim stop apart from a recoverable one (fix-nuke-completion-race). We
// arm the standalone TUI's marker before backgrounding the stop. A connected
// TUI records the outgoing process in the shared database before it signals
// the session so the daemon can finalize that process's exit.
//
// The session stop is backgrounded (heraGoSafe), not run inline: in a
// daemon-connected TUI, HasSession/Stop are blocking RPC round-trips
// (client.Stop → Daemon.StopSession, possibly proxied again to the
// session-supervisor), not the in-process runner's near-instant SIGTERM.
// heraDoCascadeNuke calls this once per nuked task on the tview main
// goroutine — running Stop() inline there means a bulk cascade (dozens of
// tasks across several coordinators) blocks Draw/input/tick for N times the
// per-call RPC latency: a multi-second total UI freeze with nothing to panic
// on, which reads as a silent crash to the operator (see
// gotchas/hera-view.md). Deferring it only changes WHEN the SIGTERM lands,
// never what's safe to read concurrently — Stop() never mutates anything a
// pane poller touches without its own lock.
func (a *App) heraReclaimAndArchiveTask(taskID string) (reclaimed bool) {
	t, err := a.db.Get(taskID)
	if err != nil || t == nil {
		uxlog.Log("[hera-view] nuke: task %s not found, skip reclaim: %v", taskID, err)
		return false
	}
	runner := a.runner
	if localDB, ok := a.db.(*db.DB); a.daemonConnected && ok {
		heraGoSafe("nuke: reclaim task "+taskID, func() {
			a.reclaimConnectedHeraTask(runner, localDB, taskID)
		})
		return t.Worktree != ""
	}

	release := func() {}
	if database, ok := a.db.(*db.DB); ok {
		var acquired bool
		release, acquired, err = tryLockStandaloneReclaim(database, taskID)
		if err != nil {
			uxlog.Log("[hera-view] nuke: standalone reclaim lock failed task=%s: %v", taskID, err)
			return false
		}
		if !acquired {
			heraGoSafe("nuke: wait for standalone reclaim "+taskID, func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				releaseSession, err := database.LockSessionMutation(ctx, taskID)
				if err != nil {
					uxlog.Log("[hera-view] nuke: standalone session wait failed task=%s: %v", taskID, err)
					return
				}
				unlock, err := database.LockHeraReclaim(ctx, taskID)
				if err != nil {
					releaseSession()
					uxlog.Log("[hera-view] nuke: standalone reclaim wait failed task=%s: %v", taskID, err)
					return
				}
				a.reclaimStandaloneHeraTask(runner, taskID, func() { unlock(); releaseSession() })
			})
			return t.Worktree != ""
		}
	}
	return a.reclaimStandaloneHeraTask(runner, taskID, release)
}

func tryLockStandaloneReclaim(database *db.DB, taskID string) (func(), bool, error) {
	releaseSession, acquired, err := database.TryLockSessionMutation(taskID)
	if err != nil || !acquired {
		return nil, false, err
	}
	releaseBinding, acquired, err := database.TryLockHeraReclaim(taskID)
	if err != nil || !acquired {
		releaseSession()
		return nil, false, err
	}
	return func() { releaseBinding(); releaseSession() }, true, nil
}

func (a *App) reclaimStandaloneHeraTask(runner agent.SessionProvider, taskID string, release func()) bool {
	t, err := a.db.Get(taskID)
	if err != nil {
		release()
		return false
	}
	var archiveErr error
	if database, ok := a.db.(*db.DB); ok {
		allowed, err := database.HasUnsettledHeraNuke(taskID)
		if err != nil || !allowed {
			uxlog.Log("[hera-view] nuke: standalone reclaim guard task=%s allowed=%t err=%v", taskID, allowed, err)
			release()
			return false
		}
		lease, err := database.HeraResidentReclaimLease(taskID)
		if err != nil || lease != nil {
			uxlog.Log("[hera-view] nuke: standalone deferred resident cleanup task=%s err=%v", taskID, err)
			release()
			return false
		}
		bindings, err := database.ListHeraLiveBindingsByTask(taskID)
		if err != nil || len(bindings) != 0 {
			uxlog.Log("[hera-view] nuke: standalone binding guard task=%s live=%d err=%v", taskID, len(bindings), err)
			release()
			return false
		}
		archiveErr = database.ArchiveHeraReclaim(t.ID)
	} else {
		archiveErr = a.db.SetArchived(t.ID, true)
	}
	if archiveErr != nil {
		uxlog.Log("[hera-view] nuke: archive task failed task=%s: %v", t.ID, archiveErr)
		release()
		return false
	}
	wasLive := t.Status == model.StatusInProgress
	if wasLive && !a.daemonConnected {
		a.markHeraReclaimPending(taskID)
	}
	if t.Status == model.StatusInReview {
		if sErr := a.db.SetStatus(t.ID, model.StatusComplete); sErr != nil {
			uxlog.Log("[hera-view] nuke: complete task failed task=%s: %v", t.ID, sErr)
		}
	}
	heraGoSafe("nuke: stop session and reclaim "+taskID, func() {
		defer release()
		if local, ok := runner.(*agent.Runner); ok {
			stopped, err := stopStandaloneReclaim(local, taskID)
			if !stopped {
				a.clearHeraReclaimPending(taskID)
			}
			if err != nil {
				uxlog.Log("[hera-view] nuke: standalone owner not retired task=%s: %v", taskID, err)
				return
			}
		} else if runner.HasSession(taskID) {
			if err := runner.Stop(taskID); err != nil {
				uxlog.Log("[hera-view] nuke: stop session failed task=%s: %v", taskID, err)
				a.clearHeraReclaimPending(taskID)
				return
			}
		} else {
			a.clearHeraReclaimPending(taskID)
		}
		a.removeHeraReclaimedWorktree(t)
	})
	return t.Worktree != ""
}

func stopStandaloneReclaim(runner *agent.Runner, taskID string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	stopped := false
	for {
		if err := runner.CheckReclaimSessionRetired(taskID); err == nil {
			return stopped, nil
		} else if !errors.Is(err, agent.ErrSessionStarting) {
			return stopped, err
		}
		if !stopped {
			sess, err := agent.AttachableSession(runner, taskID)
			if err == nil && sess != nil {
				if err := runner.StopTreeForPID(taskID, sess.PID()); err == nil {
					stopped = true
				} else if !errors.Is(err, agent.ErrSessionStarting) && !errors.Is(err, agent.ErrSessionNotFound) {
					return stopped, err
				}
			}
		}
		select {
		case <-ctx.Done():
			return stopped, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (a *App) removeHeraReclaimedWorktree(t *model.Task) {
	repoDir := agent.ResolveDir(t, a.db.Config())
	if t.Worktree != "" {
		agent.RemoveWorktreeAndBranch(t.Worktree, t.Branch, repoDir)
		a.heraPruneReclaimedTask(t.ID)
		return
	}
	if t.Branch != "" && repoDir != "" {
		if result := agent.CleanupTaskGit("", t.Branch, repoDir); result.Failed() {
			uxlog.Log("[hera-view] nuke: branch cleanup failed task=%s: %s", t.ID, result.Err)
			return
		}
	}
	if database, ok := a.db.(*db.DB); !a.daemonConnected && ok {
		if err := database.MarkHeraReclaimCleaned(t.ID); err != nil {
			uxlog.Log("[hera-view] nuke: could not release archived task task=%s: %v", t.ID, err)
		}
	}
}

func (a *App) reclaimConnectedHeraTask(runner agent.SessionProvider, database *db.DB, taskID string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	unlock, err := database.LockSessionMutation(ctx, taskID)
	if err != nil {
		uxlog.Log("[hera-view] nuke: session lock failed task=%s: %v", taskID, err)
		return
	}
	defer unlock()
	releaseReclaim, err := database.LockHeraReclaim(ctx, taskID)
	if err != nil {
		uxlog.Log("[hera-view] nuke: reclaim lock unavailable task=%s: %v", taskID, err)
		return
	}
	defer releaseReclaim()

	allowed, err := database.HasUnsettledHeraNuke(taskID)
	if err != nil || !allowed {
		uxlog.Log("[hera-view] nuke: reclaim guard task=%s allowed=%t err=%v", taskID, allowed, err)
		return
	}
	lease, err := database.HeraResidentReclaimLease(taskID)
	if err != nil || lease != nil {
		uxlog.Log("[hera-view] nuke: deferred resident cleanup task=%s err=%v", taskID, err)
		return
	}
	task, err := database.Get(taskID)
	if err != nil {
		uxlog.Log("[hera-view] nuke: reload task failed task=%s: %v", taskID, err)
		return
	}
	owner, ok := runner.(agent.HeraReclaimSessionOwner)
	if !ok {
		uxlog.Log("[hera-view] nuke: owner cannot certify reclaim task=%s", taskID)
		return
	}
	pending, err := database.HeraReclaimStopPending(taskID)
	if err != nil || pending {
		uxlog.Log("[hera-view] nuke: reclaim already pending task=%s pending=%t err=%v", taskID, pending, err)
		return
	}
	bindings, err := database.ListHeraLiveBindingsByTask(taskID)
	if err != nil || len(bindings) != 0 {
		uxlog.Log("[hera-view] nuke: reclaim binding guard task=%s live=%d err=%v", taskID, len(bindings), err)
		return
	}
	if err := database.ArchiveHeraReclaim(taskID); err != nil {
		uxlog.Log("[hera-view] nuke: archive task failed task=%s: %v", taskID, err)
		return
	}
	if task.Status == model.StatusInReview {
		if err := database.SetStatus(taskID, model.StatusComplete); err != nil {
			uxlog.Log("[hera-view] nuke: complete task failed task=%s: %v", taskID, err)
		}
	}
	sess, err := agent.AttachableSession(runner, taskID)
	if err != nil {
		uxlog.Log("[hera-view] nuke: scoped stop deferred task=%s: %v", taskID, err)
		return
	}
	if sess == nil {
		if err := owner.CheckReclaimSessionRetired(taskID); err != nil {
			uxlog.Log("[hera-view] nuke: retirement not confirmed task=%s: %v", taskID, err)
			return
		}
		a.removeHeraReclaimedWorktree(task)
		return
	}

	pid := sess.PID()
	if err := herasvc.RequestScopedReclaimStop(database, owner, taskID, pid); err != nil {
		uxlog.Log("[hera-view] nuke: scoped stop failed task=%s pid=%d: %v", taskID, pid, err)
		return
	}
	// The sweep waits for both retirement and the daemon's exit finalization.
	uxlog.Log("[hera-view] nuke: scoped stop accepted task=%s pid=%d", taskID, pid)
}

// heraPruneReclaimedTask hard-deletes taskID's row once its worktree+branch
// reclaim has completed (add-hera-nuke-cleanup Stage 2), turning the
// nuke-then-archive pair into a genuine row deletion instead of a
// permanently-archived husk. Called from inside heraReclaimAndArchiveTask's
// backgrounded RemoveWorktreeAndBranch goroutine, after it returns.
//
// Gated on !a.runner.HasSession(taskID): a task still in_progress at nuke
// time has its OWN session stop backgrounded (see the goroutine above this
// one) and is not yet settled — handleSessionExitUI's fix-nuke-completion-race
// handling (markHeraReclaimPending/consumeHeraReclaimPending) must still see
// the row to land it at complete once that exit is observed (design.md
// Decision D3). Pruning here first would make that handler silently no-op,
// orphaning the in-memory marker. Such a task is left entirely to the
// periodic/startup reconciliation sweep, which by construction only ever
// runs after the session has actually exited.
//
// No live-binding check is needed here: PruneTasks itself re-verifies
// no-live-hera-binding at delete time, so a binding not yet ended by the
// caller's own (near-simultaneous, main-goroutine) heraOps.NukeRole call
// safely no-ops as skippedHeraBound rather than racing it — the row is
// picked up by the next sweep instead.
func (a *App) heraPruneReclaimedTask(taskID string) {
	if a.runner.HasSession(taskID) {
		uxlog.Log("[hera-view] nuke: prune skipped task=%s (session still live)", taskID)
		return
	}
	d, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	pruned, skipped, err := d.PruneHeraReclaimedTask(taskID)
	if err != nil {
		uxlog.Log("[hera-view] nuke: prune task failed task=%s: %v", taskID, err)
		return
	}
	switch {
	case len(pruned) > 0:
		uxlog.Log("[hera-view] nuke: pruned task row %s (worktree reclaim confirmed)", taskID)
	case skipped > 0:
		uxlog.Log("[hera-view] nuke: prune skipped task=%s (still hera-bound)", taskID)
	}
}

// heraCascadeNukeFrom confirms then NUKES the entire subtree rooted at rootID —
// the orchestrator itself plus every orchestrator nested beneath it through the
// worker→coordinator bridge — and reclaims their worktrees. rootID may be a
// TOP-LEVEL coordinator (the Ctrl+D-on-header path) or a nested sub-coordinator
// reached through a bridging worker row; BridgeSubtree walks the same hierarchy
// either way. NOTHING is hard-deleted: the orchestrator + role rows are stamped
// NUKED (removed from the rail, inboxes preserved, recoverable via the DB) and
// each sole-bound task row is archived; only the worktree + branch are reclaimed.
// The confirm modal is explicit about the RECLAIM: it tells the operator how many
// orchestrators and agents are removed and how many worktrees+branches are
// reclaimed. Tasks bound in another (non-subtree) orchestrator are preserved —
// multi-binding safety (left fully alone).
//
// fix-hera-nuke-cleanup Stage 5 additionally runs a Tier D discovery pass
// (classifyStackedBranchesForCascade) over whatever reclaimed task classifies
// NOT-SAFE via Tier A: it rescues any OTHER task stacked on top of it via
// base_branch that would otherwise never get cleaned up, walks the operator
// through each one individually (heraReviewStackedBranches), and deletes
// whatever they keep alongside the subtree's own worktrees.
func (a *App) heraCascadeNukeFrom(rootID int64) {
	if a.heraOps == nil {
		return
	}
	// The subtree snapshot is captured point-in-time (modal-open). The app tick
	// can rebuild the rail model while the confirm is open, but every op below
	// re-validates against the LIVE DB (heraTaskBoundOutside re-queries,
	// heraReclaimAndArchiveTask re-fetches, NukeOrchestrator keys on the stable
	// id), so a stale pointer never nukes the wrong row — at worst a role added
	// after modal-open keeps its task (recoverable from the Tasks tab).
	subtree := a.heraPage.Rail().Model().BridgeSubtree(rootID)
	if len(subtree) == 0 {
		return
	}
	subtreeIDs := make(map[int64]bool, len(subtree))
	for _, o := range subtree {
		subtreeIDs[o.ID] = true
	}
	// Count distinct managed tasks and, accurately, how many worktrees the cascade
	// reclaims: a task's worktree is reclaimed iff it has NO live binding OUTSIDE
	// the subtree (an internal bridge task between two subtree orchestrators counts
	// as in-subtree and IS reclaimed). This matches the action below exactly, so the
	// modal never undercounts internal-bridge worktrees in a deep (≥2 level) subtree.
	agents, worktrees, preserved := 0, 0, 0
	seen := make(map[string]bool)
	var reclaimIDs []string
	for _, o := range subtree {
		for i := range o.Roles {
			r := &o.Roles[i]
			if !r.Live || r.TaskID == "" {
				continue
			}
			if r.Kind != db.HeraKindCoordinator {
				agents++
			}
			if seen[r.TaskID] {
				continue
			}
			seen[r.TaskID] = true
			if a.heraTaskBoundOutside(r.TaskID, subtreeIDs) {
				preserved++
			} else {
				worktrees++
				reclaimIDs = append(reclaimIDs, r.TaskID)
			}
		}
	}
	title := "Nuke " + subtree[0].Name + " and its whole team?"
	openConfirm := func(confirmed int, extra []stackedBranchCandidate) {
		msg := fmt.Sprintf(
			"This removes %d orchestrator(s) and %d agent(s) from the rail and reclaims %d worktree(s) + branch(es), stopping their sessions. Rows are retained (recoverable via the DB). %d task(s) bound in another orchestrator are preserved. %d of %d reclaimed tasks confirmed merged.",
			len(subtree), agents, worktrees, preserved, confirmed, len(reclaimIDs))
		if len(extra) > 0 {
			msg += fmt.Sprintf(" %d additional stacked branch(es) confirmed safe to delete.", len(extra))
		}
		a.openHeraConfirm(title, msg, func() { a.heraDoCascadeNuke(subtree, subtreeIDs, extra) })
	}
	// reviewThenConfirm walks the operator through any Tier D-discovered extra
	// branches (heraReviewStackedBranches — one at a time, each individually
	// excludable) BEFORE opening the final count-bearing cascade confirm, so
	// the aggregate message above only ever reports what the operator actually
	// kept.
	reviewThenConfirm := func(confirmed int, extra []stackedBranchCandidate) {
		if len(extra) == 0 {
			openConfirm(confirmed, nil)
			return
		}
		a.heraReviewStackedBranches(extra, func(kept []stackedBranchCandidate) {
			openConfirm(confirmed, kept)
		})
	}
	if len(reclaimIDs) == 0 {
		// Nothing to classify (e.g. every managed task is preserved) — open
		// immediately rather than paying a goroutine + QueueUpdateDraw round
		// trip for zero work.
		reviewThenConfirm(0, nil)
		return
	}
	// Merge-safety classification runs off the UI thread BEFORE any confirm
	// opens — same compute-first idiom as the single-role popup, just folded
	// into an augmented count rather than a full popup (cascade nuke keeps its
	// existing all-or-nothing confirm; add-merge-safety-review's design
	// explicitly scopes the review popup to the single-role and
	// global-Cleanup entry points only). Tier A (bounded concurrency,
	// unchanged) runs first; Tier D's stacked-branch discovery
	// (fix-hera-nuke-cleanup) then runs over whatever classified NOT-SAFE —
	// both passes complete before the confirm modal opens at all, per spec.
	go func() {
		started := time.Now()
		verdicts := a.classifyTasksConcurrentlyVerdicts(reclaimIDs)
		tierA := time.Since(started)
		confirmed := 0
		var notSafeIDs []string
		for _, id := range reclaimIDs {
			if verdicts[id].Safe {
				confirmed++
			} else {
				notSafeIDs = append(notSafeIDs, id)
			}
		}
		var extra []stackedBranchCandidate
		if len(notSafeIDs) > 0 {
			inCascade := make(map[string]bool, len(reclaimIDs))
			for _, id := range reclaimIDs {
				inCascade[id] = true
			}
			extra = a.classifyStackedBranchesForCascade(context.Background(), notSafeIDs, inCascade)
		}
		uxlog.Log("[hera-view] cascade classify: orch=%d tasks=%d safe=%d not_safe=%d stacked=%d tier_a=%s total=%s",
			rootID, len(reclaimIDs), confirmed, len(notSafeIDs), len(extra), tierA.Round(time.Millisecond), time.Since(started).Round(time.Millisecond))
		a.tapp.QueueUpdateDraw(func() { reviewThenConfirm(confirmed, extra) })
	}()
}

// heraReviewStackedBranches walks the operator through each Tier
// D-discovered extra branch (classifyStackedBranchesForCascade) one at a
// time via the existing y/n confirm modal (openHeraConfirmChoice), rather
// than a new checklist widget: internal/tui/modal/ has no multi-select
// primitive today, and adding one (plus a new `mode` + app.go dispatch case
// to drive it) would be a much larger, riskier change than reusing the
// confirm dialog already wired into every other Hera mutation. Every branch
// is reviewed independently — declining one excludes only that one
// (heraExcludeStackedBranch) and moves on to the next, so the operator can
// keep some and exclude others in the same pass. done is called exactly
// once, with the subset of extra the operator chose to keep (nil if extra is
// empty or every branch was excluded).
func (a *App) heraReviewStackedBranches(extra []stackedBranchCandidate, done func([]stackedBranchCandidate)) {
	a.heraReviewStackedBranchesStep(extra, nil, 0, done)
}

// heraReviewStackedBranchesStep reviews extra[i], then recurses for i+1 —
// via BOTH openHeraConfirmChoice outcomes, so the sequence advances whether
// the operator keeps (onYes) or excludes (onNo) the current branch. Reaching
// the end of extra (i >= len(extra)) calls done with whatever was kept so
// far.
func (a *App) heraReviewStackedBranchesStep(extra []stackedBranchCandidate, kept []stackedBranchCandidate, i int, done func([]stackedBranchCandidate)) {
	if i >= len(extra) {
		done(kept)
		return
	}
	c := extra[i]
	title := fmt.Sprintf("Also delete stacked branch %q?", c.Branch)
	msg := fmt.Sprintf(
		"Confirmed safe to delete (%s) — it belongs to a task in the same base_branch stack that never opened its own PR. Declining excludes it from this and every future cleanup pass.",
		c.Tier)
	a.openHeraConfirmChoice(title, msg,
		func() { a.heraReviewStackedBranchesStep(extra, append(kept, c), i+1, done) },
		func() {
			if err := a.heraExcludeStackedBranch(c); err != nil {
				uxlog.Log("[hera-view] cascade: exclude stacked branch %q failed: %v", c.Branch, err)
			}
			a.heraReviewStackedBranchesStep(extra, kept, i+1, done)
		},
	)
}

// heraExcludeStackedBranch persists the operator's decision to skip deleting
// a Tier D-discovered extra branch (db.ExcludeCleanupBranch), scoped to that
// branch's own task — the SAME record both classifyStackedBranchesForCascade
// (this cascade's own re-check, next time it runs) and the daemon-side
// reconciliation sweep (internal/hera/reclaim_sweep.go's
// reconcileStackedBranches) read before ever re-offering or auto-deleting a
// branch again. Local-mode only, matching every other *db.DB-specific
// helper in this file; a nil error in remote mode is a silent no-op (the
// Hera mutation keyset is already inert there — see heraOps's own nil guard).
func (a *App) heraExcludeStackedBranch(c stackedBranchCandidate) error {
	d, ok := a.db.(*db.DB)
	if !ok {
		return nil
	}
	return d.ExcludeCleanupBranch(c.TaskID, c.Branch)
}

// heraTaskBoundOutside reports whether taskID holds at least one LIVE binding to
// an orchestrator NOT in the subtree set — i.e. it must be preserved on cascade
// (multi-binding safety: left fully alone, not archived, worktree kept). A task
// bound only within the subtree (including an internal bridge between two subtree
// orchestrators) returns false and is reclaimed + archived. A query error errs on
// the side of preserving (returns true).
func (a *App) heraTaskBoundOutside(taskID string, subtreeIDs map[int64]bool) bool {
	d, ok := a.db.(*db.DB)
	if !ok {
		return true
	}
	live, err := d.ListHeraLiveBindingsByTask(taskID)
	if err != nil {
		return true
	}
	for _, b := range live {
		if !subtreeIDs[b.OrchestratorID] {
			return true
		}
	}
	return false
}

// heraDoCascadeNuke performs the subtree teardown after the operator confirms.
// NOTHING is hard-deleted. For each orchestrator it:
//   - reclaims the worktree + branch and ARCHIVES every managed task whose live
//     bindings are ALL within the subtree (heraReclaimAndArchiveTask: stop session
//   - RemoveWorktreeAndBranch + db.SetArchived). A task bound OUTSIDE the subtree
//     (e.g. a bridge task still held by a non-subtree parent) is preserved — left
//     fully alone (not archived, worktree kept).
//   - NUKES every LIVE role row + ends its binding (Ops.NukeRole — stamps nuked_at,
//     removes the row from the rail; never DeleteHeraRole);
//   - NUKES the orchestrator row (Ops.NukeOrchestrator — NOT DeleteHeraOrchestrator).
//
// Decide task eligibility before ending its first binding. Dispatch reclaim
// after every subtree binding mutation, so shared tasks have no remaining
// subtree bindings and a failed mutation can still disqualify the task.
//
// extra is Stage 5's Tier D-discovered, operator-reviewed set of additional
// origin branches (fix-hera-nuke-cleanup, classifyStackedBranchesForCascade +
// heraReviewStackedBranches) — deleted alongside the subtree's own worktrees
// via heraDeleteStackedBranches, backgrounded like every other git op in this
// function. May be nil/empty (the common case: no not-safe candidate had a
// rescuable base_branch stack).
func (a *App) heraDoCascadeNuke(subtree []*hera.OrchView, subtreeIDs map[int64]bool, extra []stackedBranchCandidate) {
	// Refuse the WHOLE cascade before any side effect (session stops included)
	// when any role in the subtree is a pending graduate.
	if a.graduationPendingAny(subtreeTaskIDs(subtree), "cascade nuke") {
		return
	}
	reclaimable := make(map[string]bool)
	var candidates []string
	var operationErr error
	for _, o := range subtree {
		for i := range o.Roles {
			r := &o.Roles[i]
			if !r.Live {
				continue
			}
			if _, seen := reclaimable[r.TaskID]; !seen && r.TaskID != "" {
				reclaimable[r.TaskID] = !a.heraTaskBoundOutside(r.TaskID, subtreeIDs)
				candidates = append(candidates, r.TaskID)
			}
			if err := a.heraOps.NukeRole(r); err != nil {
				uxlog.Log("[hera-view] cascade: nuke role %d failed: %v", r.RoleID, err)
				reclaimable[r.TaskID] = false
				operationErr = err
			}
		}
	}
	if operationErr == nil {
		for _, o := range subtree {
			if err := a.heraOps.NukeOrchestrator(o.ID); err != nil {
				operationErr = err
				for _, role := range o.Roles {
					if role.Live {
						reclaimable[role.TaskID] = false
					}
				}
			}
		}
	}
	if operationErr != nil {
		a.statusbar.SetError("Nuke sub-team failed: " + operationErr.Error())
	}
	for _, taskID := range candidates {
		if reclaimable[taskID] {
			a.heraReclaimAndArchiveTask(taskID)
		}
	}
	if operationErr == nil && len(extra) > 0 {
		heraGoSafe("cascade: delete stacked branches", func() {
			a.heraDeleteStackedBranches(extra)
		})
	}
	a.heraRefresh()
}

// heraDeleteStackedBranches deletes each Tier D-confirmed extra branch's
// local + remote git ref (agent.DeleteBranch/agent.DeleteRemoteBranch) —
// this repo's daemon runs unsandboxed with direct host git access, so no
// iris routing applies here (that routing decision is for a sandboxed CLI
// session, not the TUI/daemon). MUST be called off the UI thread (git
// shellouts) — callers background it via heraGoSafe, mirroring every other
// git op in this file.
func (a *App) heraDeleteStackedBranches(extra []stackedBranchCandidate) {
	database, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	for _, c := range extra {
		if herasvc.DeleteStackedTaskBranch(context.Background(), database, c.TaskID, c.Repository, c.Branch, c.Tip) {
			uxlog.Log("[hera-view] cascade: stacked branch cleanup ran branch=%q task=%s", c.Branch, c.TaskID)
		}
	}
}

// --- `C` clear-this-coordinator's-archive (BUG-022) -------------------------

// heraTaskReclaimable reports whether a task's worktree can be reclaimed during a
// nuke: it is reclaimable iff no LIVE binding belongs to a DIFFERENT role (so a
// task still bound live elsewhere — multi-binding — is preserved). A query error
// errs on the side of preserving (returns false).
func (a *App) heraTaskReclaimable(taskID string, roleID int64) bool {
	d, ok := a.db.(*db.DB)
	if !ok {
		return false
	}
	live, err := d.ListHeraLiveBindingsByTask(taskID)
	if err != nil {
		return false
	}
	for _, b := range live {
		if b.RoleID != roleID {
			return false
		}
	}
	return true
}

// roleReclaimTask returns the role's reclaim-target task id (its latest binding
// task, covering hidden/archived roles whose live binding already ended), or "".
func roleReclaimTask(r *hera.RoleView) string {
	if r.BridgeTaskID != "" {
		return r.BridgeTaskID
	}
	return r.TaskID
}

// heraCountReclaimable splits roles into those whose worktree will be reclaimed
// vs those preserved because the task is bound live elsewhere. Roles with no task
// are neither (just a role-row nuke).
func (a *App) heraCountReclaimable(roles []hera.RoleView) (reclaim, preserved int) {
	for i := range roles {
		tid := roleReclaimTask(&roles[i])
		if tid == "" {
			continue
		}
		if a.heraTaskReclaimable(tid, roles[i].RoleID) {
			reclaim++
		} else {
			preserved++
		}
	}
	return
}

// heraNukeArchivedRole NUKES a Tier-1 hidden (archived) role: it reclaims the
// task's worktree+branch and ARCHIVES the task when reclaimable (no live binding
// belongs to another role), then stamps the role row NUKED (Ops.NukeRole). A task
// bound live elsewhere keeps its task/worktree (only this role row is nuked —
// multi-binding isolation). NO hard delete. Returns whether a worktree reclaim
// was kicked off (for the count/log).
//
// An "archived" (hidden) role is not the same as an ENDED binding — ArchiveHeraRole
// only stamps hera_roles.archived_at, so this role's binding can still be live at
// nuke time. Ops.NukeRole (which ends it) therefore runs BEFORE
// heraReclaimAndArchiveTask is invoked, same reasoning as heraNukeRole: starting
// the reclaim's async prune step while the binding is still live races its own
// no-live-hera-binding re-check at delete time.
func (a *App) heraNukeArchivedRole(r *hera.RoleView) (reclaimed bool, err error) {
	taskID := roleReclaimTask(r)
	if taskID != "" && a.graduationPendingBlocked(taskID, "clear archive") {
		return false, db.ErrGraduationPending
	}
	doReclaim := taskID != "" && a.heraTaskReclaimable(taskID, r.RoleID)
	if err := a.heraOps.NukeRole(r); err != nil {
		uxlog.Log("[hera-view] clear archive: nuke role %d failed: %v", r.RoleID, err)
		return false, err
	}
	if doReclaim {
		reclaimed = a.heraReclaimAndArchiveTask(taskID)
	}
	return reclaimed, nil
}

// heraClearArchive (`C`) confirms then NUKES every Tier-1 hidden (archived)
// descendant WORKER in the selected coordinator's subtree — equivalent to Ctrl+D
// on each: reclaim its worktree+branch (unless bound live elsewhere), archive its
// task, and mark its role row NUKED (removed from the rail, retained in the DB).
// Scoped to the SELECTED coordinator's archive, never global. An empty archive
// surfaces "nothing to clear".
func (a *App) heraClearArchive(sel hera.Selection) {
	if a.heraOps == nil {
		return
	}
	orch := sel.Orch
	if orch == nil {
		a.statusbar.SetError("Clear archive: select a coordinator")
		return
	}
	// Scope to the SELECTED coordinator. When the cursor rests on a bridging
	// sub-coordinator row, sel.Orch is the PARENT orchestrator but the archive we
	// clear belongs to the nested CHILD — use its own orch id (mirrors the exact
	// disambiguation in heraOpenDelete's Ctrl+D cascade). A plain top-level
	// coordinator (no BridgeChildOrchID) scopes to its own orch, unchanged.
	scopeID, scopeName := orch.ID, orch.Name
	model := a.heraPage.Rail().Model()
	if sel.Role != nil && sel.BridgeChildOrchID != 0 {
		scopeID = sel.BridgeChildOrchID
		if child := model.OrchByID(scopeID); child != nil {
			scopeName = child.Name
		}
	}
	workers := hera.SubtreeArchivedWorkers(model, scopeID)
	if len(workers) == 0 {
		a.statusbar.SetInfo("Nothing to clear")
		return
	}
	var pendingIDs []string
	for i := range workers {
		pendingIDs = append(pendingIDs, roleReclaimTask(&workers[i]))
	}
	if a.graduationPendingAny(pendingIDs, "clear archive") {
		return
	}
	reclaim, preserved := a.heraCountReclaimable(workers)
	// Collect the task IDs that WILL actually be reclaimed (mirrors
	// heraCountReclaimable's own reclaimable check) so the merge-safety
	// classification below only checks tasks this action is about to destroy.
	var reclaimIDs []string
	for i := range workers {
		tid := roleReclaimTask(&workers[i])
		if tid != "" && a.heraTaskReclaimable(tid, workers[i].RoleID) {
			reclaimIDs = append(reclaimIDs, tid)
		}
	}
	openConfirm := func(confirmed int) {
		msg := fmt.Sprintf(
			"Nukes %d hidden agent(s) and reclaims %d worktree(s)+branch(es). %d preserved (bound elsewhere). Rows are retained (recoverable via the DB). %d of %d reclaimed tasks confirmed merged.",
			len(workers), reclaim, preserved, confirmed, len(reclaimIDs))
		a.openHeraConfirm("Clear "+scopeName+"'s archive?", msg, func() {
			a.heraDoClearArchive(workers)
		})
	}
	if len(reclaimIDs) == 0 {
		// Nothing to classify (every hidden worker's task is bound elsewhere) —
		// open immediately rather than paying a goroutine + QueueUpdateDraw
		// round trip for zero work.
		openConfirm(0)
		return
	}
	// Tier A classification runs off the UI thread before the confirm opens —
	// same compute-first idiom as the cascade path above; clear-archive keeps
	// its own existing aggregate-count confirm rather than the review popup
	// (add-merge-safety-review's design scopes the popup to single-role nuke
	// and the global Cleanup action only).
	go func() {
		confirmed := a.classifyTasksConcurrently(reclaimIDs)
		a.tapp.QueueUpdateDraw(func() { openConfirm(confirmed) })
	}()
}

// heraDoClearArchive nukes each hidden role in the set and refreshes.
func (a *App) heraDoClearArchive(roles []hera.RoleView) {
	var ids []string
	for i := range roles {
		ids = append(ids, roleReclaimTask(&roles[i]))
	}
	if a.graduationPendingAny(ids, "clear archive") {
		return
	}
	n, wt := 0, 0
	var firstErr error
	for i := range roles {
		reclaimed, err := a.heraNukeArchivedRole(&roles[i])
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if reclaimed {
			wt++
		}
		n++
	}
	uxlog.Log("[hera-view] clear archive: %d hidden role(s) nuked, %d worktree(s) reclaimed", n, wt)
	if firstErr != nil {
		a.statusbar.SetError(fmt.Sprintf("Cleared %d of %d archived roles (%v)", n, len(roles), firstErr))
	}
	a.heraRefresh()
}

// --- `B` force-recycle (add-coordinator-context-management) -----------------

// heraOpenForceRecycle is the `B` key: confirm, then kill-and-restart the
// selected coordinator's session in place via recycle_coord's human-forced
// (immediate, no idle wait) path — the must-have escalation for a coordinator
// that is wedged and will never go idle on its own (design.md D5). A no-op on
// anything but a coordinator selection: page.go's handleRailMutation already
// gates on IsCoordinator before firing this callback, but the check is
// repeated here since this is also the seam deciding whether to open a modal
// at all (mirrors heraOps-nil guards elsewhere in this file for remote mode).
func (a *App) heraOpenForceRecycle(sel hera.Selection) {
	if a.heraOps == nil || !sel.IsCoordinator() {
		return
	}
	role := sel.StatusRole()
	if role == nil {
		return
	}
	a.openHeraConfirm("Force recycle "+role.Name+"?",
		"Kills and restarts its session on the same task/worktree/branch, seeded from its mission, plan-DAG state, and any handoff note. Use only when the coordinator is wedged and unresponsive.",
		func() { a.heraDoForceRecycle(role) })
}

// heraDoForceRecycle runs recycle_coord's human-forced path (internal/hera):
// it never waits for idleness, unlike the self-service path a coordinator
// triggers itself via hera_status request_recycle=true — a genuinely wedged
// coordinator would never go idle on its own. Local-mode only (needs a real
// *db.DB and an agent.SessionRunner, the same constraint reviveHeraWorker's
// KickRerender has); reuses the identical daemon.HeraRecycleRunner the
// background RecycleWatcher runs on, so both paths kill/restart identically.
func (a *App) heraDoForceRecycle(role *hera.RoleView) {
	d, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	runner, ok := a.runner.(agent.SessionRunner)
	if !ok {
		uxlog.Log("[hera-view] force recycle: runner has no Recycle (remote?) — skipping role %d", role.RoleID)
		a.statusbar.SetError("Force recycle: unavailable in this mode")
		return
	}
	binding, err := d.HeraLiveBindingByRole(role.RoleID)
	if err != nil {
		a.statusbar.SetError("Force recycle failed: " + err.Error())
		uxlog.Log("[hera-view] force recycle failed: role=%d: %v", role.RoleID, err)
		return
	}
	taskID := binding.ArgusTaskID
	if task, err := d.Get(taskID); err == nil && task.IsResident() {
		if a.daemonClient == nil {
			a.statusbar.SetError("Resident recycle requires the daemon")
			return
		}
		go func() {
			err := a.daemonClient.ForceRecycleCoordinator(taskID)
			uxlog.Log("[resident] forced recycle task=%s err=%v", taskID, err)
			a.tapp.QueueUpdateDraw(func() {
				if err != nil {
					a.statusbar.SetError("Resident recycle failed: " + err.Error())
				}
				a.heraRefresh()
			})
		}()
		return
	}
	sess := a.runner.Get(taskID)
	live := sess != nil && sess.Alive()
	if !live {
		sess = nil
	}
	generation, unlock, err := a.lockDeferredSessionRestart(taskID, sess)
	if err != nil {
		a.statusbar.SetError("Force recycle failed: " + err.Error())
		uxlog.Log("[hera-view] force recycle failed: role=%d: %v", role.RoleID, err)
		return
	}
	defer unlock()

	sessionID := ""
	if t, err := d.Get(taskID); err == nil {
		sessionID = t.SessionID
	}
	// Mirror maybeKickRerender's pendingRerenderRestart bookkeeping (app.go):
	// RecycleCoord's kill+respawn is the same "session dies non-cleanly, a
	// fresh one for the SAME task follows" shape a rerender kick is, so
	// handleSessionExitUI's dedicated immediate-resume branch should handle
	// it too rather than falling through to the generic crash/stop path —
	// otherwise a coordinator open in the plain (non-hera) agent view flashes
	// an "exited" state instead of resuming gaplessly in place.
	if live {
		a.pendingRerenderRestart[taskID] = generation
	}
	rr := daemon.NewHeraRecycleRunner(d, runner, d.Config)
	if a.takkBoard != nil {
		if store := a.takkBoard.store.Load(); store != nil {
			rr.SetBoardStore(store)
		}
	}
	if err := herasvc.RecycleCoord(d, rr, role.RoleID, sessionID, herasvc.RecycleHumanForced); err != nil {
		delete(a.pendingRerenderRestart, taskID)
		a.statusbar.SetError("Force recycle failed: " + err.Error())
		uxlog.Log("[hera-view] force recycle failed: role=%d: %v", role.RoleID, err)
		return
	}
	uxlog.Log("[hera-view] force recycle: role=%d restarted", role.RoleID)
	a.heraRefresh()
}

// --- `B` bounce worker/freelance (add-worker-bounce) ------------------------

// heraOpenBounceWorker is the `B` key on a worker or freelance selection
// (design.md D5): confirm, then instruct the role's own live session to
// self-service recycle itself via hera_status(handoff_note=...,
// request_recycle=true). Distinct from heraOpenForceRecycle (coordinator-
// only, immediate kill+restart): this action never kills or restarts
// anything itself — it only asks, and the existing self-service pipeline
// (widened hera_status + RecycleWatcher, see internal/hera) completes the
// recycle once the role goes idle and makes that call (D1: no new
// RecycleTrigger, no daemon-side harvesting of the response). page.go's
// handleRailMutation already gates on Selection.IsWorkerOrFreelance before
// firing this callback, but the check is repeated here since this is also
// the seam deciding whether to open a modal at all (mirrors
// heraOpenForceRecycle's own repeated guard).
func (a *App) heraOpenBounceWorker(sel hera.Selection) {
	if a.heraOps == nil || !sel.IsWorkerOrFreelance() {
		return
	}
	role := sel.StatusRole()
	if role == nil {
		return
	}
	a.openHeraConfirm("Bounce "+role.Name+"?",
		"Asks it to hand off its current state, then restarts fresh once it does.",
		func() { a.heraDoBounceWorker(role) })
}

// heraBounceInstruction is the system-input instruction sent to a role's live
// session on confirm. It never mentions "coordinator" — the same wording
// applies to a worker or freelance role (design.md D7).
const heraBounceInstruction = lastexchange.SystemTurnPrefix + "You've been asked to bounce (fresh session, same task/worktree/branch). " +
	"Please wrap up: call hera_status with handoff_note summarizing what's done, the current state, and what's next — plus an \"Open with the user\" section (the user's last unresolved question or request, your latest answer or thinking on it, any decision the user still owes, or \"none\") — and request_recycle=true, so your session restarts fresh once you go idle."

// heraDoBounceWorker sends heraBounceInstruction to role's live session via
// WriteInput with agentview.OriginSystem — a plain queued input, not a
// reliable-notify delivery (no idle gating, no retry): the confirm modal is
// the human speed bump this
// path relies on (design.md Risks), and D6 explicitly rules out a
// fallback/timeout if the role never responds. No daemon-side kill/restart
// call happens here; the role's own subsequent hera_status call is what
// drives the rest via the widened self-service pipeline (Stages 2-3).
func (a *App) heraDoBounceWorker(role *hera.RoleView) {
	taskID := roleReclaimTask(role)
	if taskID == "" {
		return
	}
	sess := a.runner.Get(taskID)
	if sess == nil || !sess.Alive() {
		uxlog.Log("[hera-view] bounce: no live session for role=%d task=%s — skipping", role.RoleID, taskID)
		a.statusbar.SetError("Bounce: session not live")
		return
	}
	if _, err := sess.WriteInput([]byte(heraBounceInstruction), agentview.OriginSystem); err != nil {
		uxlog.Log("[hera-view] bounce: write failed role=%d task=%s: %v", role.RoleID, taskID, err)
		a.statusbar.SetError("Bounce failed: " + err.Error())
		return
	}
	uxlog.Log("[hera-view] bounce: instruction sent role=%d task=%s", role.RoleID, taskID)
	a.statusbar.SetInfo("Bounce instruction sent to " + role.Name)
}

// heraReattach revives the session backing the selected role's task. The page
// fires it on Enter for a dead session (any role) or a live worker/freelance
// role. Two branches:
//
//   - DEAD session (runner has no live session) → restart it via startSession
//     (resumes via --session-id when a SessionID exists), UNLESS the selection
//     is a worker/freelance role whose task is awaiting coordinator close-out
//     (add-enter-closeout-guard) — see heraTaskClosedOut. Coordinators are
//     unaffected (no ready_to_close concept; always restarted).
//   - LIVE worker/freelance session → it may be SIGTSTP-suspended or otherwise
//     stuck while still "alive" (Alive() can't tell a stopped process from a
//     running one). Revive it the same way the Tasks pane reconnects a live
//     session: an idle-gated in-place stop+resume (reviveHeraWorker). A busy
//     worker, or one parked at a user prompt, is left untouched.
func (a *App) heraReattach(sel hera.Selection) {
	// FocusTaskID resolves the coordinator task for a header (folded coordinator)
	// selection, where the selected role is nil.
	taskID := sel.FocusTaskID()
	if taskID == "" {
		return
	}
	t, err := a.db.Get(taskID)
	if err != nil || t == nil {
		uxlog.Log("[hera-view] reattach: task %s not found: %v", taskID, err)
		return
	}
	sess := a.runner.Get(taskID)
	if sess == nil || !sess.Alive() {
		if sel.IsWorkerOrFreelance() {
			closedOut, err := a.heraTaskClosedOut(taskID)
			if err != nil {
				uxlog.Log("[hera-view] reattach: closeout check failed task=%s: %v", taskID, err)
				a.statusbar.SetError("Reattach check failed: " + err.Error())
				return
			}
			if closedOut {
				a.heraReattachClosedOut(t)
				return
			}
		}
		uxlog.Log("[hera-view] reattach: restarting dead session for task %s (%s)", t.ID, t.Name)
		a.startSession(t)
		a.heraRefresh()
		return
	}
	// Live coordinator: navigate-only (operator-interactive), never auto-restart.
	if sel.IsCoordinator() {
		uxlog.Log("[hera-view] reattach: live coordinator task %s — navigate only", t.ID)
		return
	}
	a.reviveHeraWorker(t, sess)
}

// heraReattachClosedOut handles Enter on a closed-out worker/freelance task's
// dead session, viewed from the Hera tab (add-hera-closeout-banner). The
// shared three-step sequence (arm on first Enter, dismiss-to-replay on the
// second, actually revive on the third — add-force-revive-third-enter,
// superseding design.md Decision 4's original "no separate third state")
// lives in reattachClosedOut, reused identically by the plain Tasks tab's
// handleAgentKey Enter-to-restart block (add-enter-closeout-guard-parity) so
// the SAME task behaves the same way regardless of which tab it's viewed
// from.
//
// heraReattach only calls this when sel.IsWorkerOrFreelance() is true, which
// — per applySelection's routing (internal/tui/hera/panes.go) — always means
// the agent pane (never the coordinator pane) is the one bound to t.ID, so
// AgentPane() needs no taskID-matching accessor.
func (a *App) heraReattachClosedOut(t *model.Task) {
	a.reattachClosedOut(a.heraPage.AgentPane(), t)
}

// heraTaskClosedOut reports whether taskID's worker/freelance binding is
// awaiting coordinator close-out — the SAME guard ReviveHeraWorkerToInProgress
// applies (meta:hera.ready_to_close, or a terminal done/failed role-status),
// reused here so heraReattach's dead-session branch can't casually undo an
// accepted or self-reported-done worker's completion just because its session
// happens to be dead (add-enter-closeout-guard: pressing Enter on such a row
// used to call startSession unconditionally, which flips the task straight to
// in_progress with zero Hera awareness — the session then exits almost
// immediately with nothing to resume, and the ordinary post-exit rule rolls it
// to in_review, silently undoing the close-out).
//
// Local-mode only: heraReattach's only caller (the native Hera page) already
// renders an "unavailable" banner in remote mode (see gotchas/remote-tui.md),
// so this type assertion always succeeds in practice; the false/nil fallback
// exists only so a future remote-reachable caller degrades safely (fails
// open, matching the pre-fix behavior) instead of panicking.
func (a *App) heraTaskClosedOut(taskID string) (bool, error) {
	dbv, ok := a.db.(*db.DB)
	if !ok {
		return false, nil
	}
	return dbv.HeraWorkerAwaitingCloseout(taskID)
}

// heraKickRestartClosedOut is the SIBLING guard to heraTaskClosedOut for
// every caller that only has a bare taskID and no hera.Selection to call
// IsWorkerOrFreelance() on — it resolves the equivalent scoping itself via
// TaskHoldsLiveHeraWorkerOrFreelanceBinding before delegating to the SAME
// heraTaskClosedOut predicate, reused rather than reimplemented — keeping a
// coordinator's own task unaffected (always eligible to restart, exactly as
// heraReattach leaves it) even though a coordinator's role status CAN
// independently reach `done` via BUG-014's header s/S cycling.
//
// Originally added for handleSessionExitUI's pendingRerenderRestart branch
// (the size-drift kill+resume "kick", BUG-074/BUG-076), a keypress-less
// entry point into the exact same unconditional startSession-on-a-closed-
// out-task gap (add-fix-resize-kick-closeout). Reused again by the plain
// Tasks tab's handleAgentKey Enter-to-restart block and onTaskSelect's
// auto-start branch (add-enter-closeout-guard-parity) — those also only have
// a bare *model.Task, not a hera.Selection, and need the identical scoping.
//
// Local-mode only, matching heraTaskClosedOut: the false/nil fallback lets a
// future remote-reachable caller fail open (restart proceeds) rather than
// panic.
func (a *App) heraKickRestartClosedOut(taskID string) (bool, error) {
	dbv, ok := a.db.(*db.DB)
	if !ok {
		return false, nil
	}
	workerOrFreelance, err := dbv.TaskHoldsLiveHeraWorkerOrFreelanceBinding(taskID)
	if err != nil || !workerOrFreelance {
		return false, err
	}
	return a.heraTaskClosedOut(taskID)
}

// reviveHeraWorker brings a live-but-stuck worker session back. A SIGTSTP'd or
// otherwise stalled agent is idle (no recent output) and not parked at a user
// prompt; that is the signature we revive. The revive reuses the runner's
// pending restart primitive, with explicit fresh recovery for missing
// transcripts. The runner/daemon owns the stop and restart.
// We deliberately do NOT reuse the TUI-side pendingRerenderRestart path
// (handleSessionExitUI), because that only restarts while the operator is
// viewing the task in the agent view; from the Hera tab it would settle the
// worker at InReview instead of resuming it. KickRerender resumes regardless of
// which tab is active, so the worker comes straight back via --session-id.
//
// A busy worker (still producing output) or one parked at a user prompt is left
// alone, so we never interrupt real work or dismiss a pending question. The
// liveness/idle reads hit the daemon over RPC, so they run on a background
// goroutine and the decision is dispatched back via QueueUpdateDraw — never
// block the tview main goroutine (mirrors maybeKickRerender).
func (a *App) reviveHeraWorker(task *model.Task, sess agent.SessionHandle) {
	if task == nil || sess == nil || !sess.Alive() {
		return
	}
	if task.SessionID == "" {
		uxlog.Log("[hera-view] revive: task %s has no session ID — cannot resume in place", task.ID)
		return
	}
	runner, ok := a.runner.(agent.SessionRunner)
	if !ok {
		uxlog.Log("[hera-view] revive: runner has no KickRerender (remote?) — skipping task %s", task.ID)
		return
	}
	if runner.HasPendingRestart(task.ID) {
		return // a kick is already in flight
	}
	taskID := task.ID
	cfg := a.db.Config()
	rows, cols := a.spawnPTYSize(taskID)
	go func() {
		idle := sess.IsIdle()
		blocked := sessionBlockedOnPrompt(taskID, idle)
		a.tapp.QueueUpdateDraw(func() {
			if !sess.Alive() || runner.HasPendingRestart(taskID) {
				return
			}
			if !idle {
				uxlog.Log("[hera-view] revive: task=%s busy — not interrupting", taskID)
				return
			}
			if blocked {
				uxlog.Log("[hera-view] revive: task=%s blocked on prompt — preserving question", taskID)
				return
			}
			uxlog.Log("[hera-view] revive: kicking suspended/stuck session task=%s session=%s", taskID, task.SessionID)
			a.statusbar.SetInfo("Reviving session…")
			oldID := task.SessionID
			kickTask := *task
			go func() {
				err := agent.KickRevive(runner, &kickTask, cfg, rows, cols)
				if err == nil && kickTask.SessionID != oldID {
					var latest *model.Task
					latest, err = a.db.Get(taskID)
					if err == nil && latest == nil {
						err = fmt.Errorf("task %s disappeared during revive", taskID)
					}
					if err == nil {
						latest.SessionID = kickTask.SessionID
						err = a.db.Update(latest)
					}
				}
				a.tapp.QueueUpdateDraw(func() {
					if err != nil {
						a.statusbar.SetError("Revive failed: " + err.Error())
						uxlog.Log("[resume] revive failed task=%s: %v", taskID, err)
						return
					}
					task.SessionID = kickTask.SessionID
					uxlog.Log("[resume] revive accepted task=%s session=%s", taskID, kickTask.SessionID)
					a.reviveRestoreInProgress(taskID)
					a.heraRefresh()
				})
			}()
		})
	}()
}

// reviveRestoreInProgress restores a just-revived worker's task to in_progress
// — the inverse of the in_review close-out roll (BUG-B). Called right after a
// successful in-place revive kick. The shared *db.DB helper enforces the
// BUG-050 guard: a genuinely-finished worker (ready_to_close, or role-status
// done|failed) is LEFT in in_review. Local store only — the restore goes
// through *db.DB directly, so --remote mode is a no-op (the live local daemon
// owns the same flip on its own supervisor reattach).
func (a *App) reviveRestoreInProgress(taskID string) {
	dbv, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	if restored, err := dbv.ReviveHeraWorkerToInProgress(taskID); err != nil {
		uxlog.Log("[hera-view] revive: restore in_progress failed task=%s: %v", taskID, err)
	} else if restored {
		uxlog.Log("[hera-view] revive: restored task=%s to in_progress", taskID)
	}
}

// --- `J` adopt / reparent ---------------------------------------------------

// heraOpenAdopt is the `J` key: adopt a freelancer into, or re-parent a
// coordinator under, a chosen orchestrator. It dispatches on the current rail
// selection (coordinator first, then freelancer), opens the orchestrator
// picker, and runs the mutation on selection. Every non-adoptable selection
// gets visible statusbar feedback — never a silent no-op. Inert in remote mode
// (heraAdoptOps is nil).
func (a *App) heraOpenAdopt(sel hera.Selection) {
	if a.heraAdoptOps == nil {
		return
	}
	// Coordinator selection (role row OR orchestrator header) → re-parent.
	if childOrchID, name, coordTaskID, ok := heraCoordReparentTarget(sel); ok {
		a.heraAdoptCoordinator(childOrchID, name, coordTaskID)
		return
	}
	// Freelancer selection → adopt as a worker.
	if r := sel.Role; r != nil && r.Kind == db.HeraKindFreelance && !r.Archived {
		a.heraAdoptFreelancer(r)
		return
	}
	a.statusbar.SetError("J: select a freelancer or a coordinator to adopt")
}

// heraCoordReparentTarget reports whether sel is a coordinator that `J` can
// re-parent / detach, returning the child orchestrator id, a display name, and
// the coordinator's argus task hint (may be empty for a dormant coordinator —
// the op resolves it from the coord role's latest binding). Three shapes qualify:
//
//   - a coordinator-kind role row (defensive — coordinators fold into the header);
//   - a non-archived orchestrator header whose orchestrator has a coordinator role;
//   - a non-archived WORKER-bridge row: a nested sub-coordinator renders as a
//     headerless worker row in its parent (rail.go bridge placement), so its
//     Role.Kind is worker, but the rail stamps the bridged CHILD orchestrator id
//     on Selection.BridgeChildOrchID (the SAME field the Ctrl+D cascade reads).
//     That worker row IS the child's coordinator, so it routes the coordinator
//     detach/re-parent path against the CHILD orch. Only a bridge row qualifies
//     (BridgeChildOrchID != 0) — a PLAIN worker is never misclassified.
//
// Without this third shape, `J` on an already-nested sub-coordinator falls
// through to the "select a coordinator" error — the #814 follow-up bug.
func heraCoordReparentTarget(sel hera.Selection) (childOrchID int64, name, coordTaskID string, ok bool) {
	if r := sel.Role; r != nil {
		if r.Kind == db.HeraKindCoordinator && !r.Archived && sel.Orch != nil && !sel.Orch.Archived {
			return sel.Orch.ID, r.Name, r.TaskID, true
		}
		// A non-archived worker row that bridges a child orchestrator is that
		// child's coordinator — target the CHILD orch, not the parent worker role.
		// The coord task hint comes from the bridge task (live, else structural).
		if r.Kind == db.HeraKindWorker && !r.Archived && sel.BridgeChildOrchID != 0 {
			return sel.BridgeChildOrchID, r.Name, roleReclaimTask(r), true
		}
		return 0, "", "", false
	}
	if o := sel.Orch; o != nil && !o.Archived {
		for i := range o.Roles {
			// Skip an archived coordinator role for symmetry with the role-row
			// branch above (BuildModel includes archived roles in OrchView.Roles).
			if o.Roles[i].Kind == db.HeraKindCoordinator && !o.Roles[i].Archived {
				return o.ID, o.Name, o.CoordTaskID(), true
			}
		}
	}
	return 0, "", "", false
}

// heraAdoptFreelancer opens the orchestrator picker for a freelancer and, on
// selection, creates the worker role + binding. Project + worktree are resolved
// from the freelancer's task row (authoritative — matches heraSpawnWorker).
func (a *App) heraAdoptFreelancer(r *hera.RoleView) {
	if r.TaskID != "" && a.graduationPendingBlocked(r.TaskID, "adopt") {
		return
	}
	if r.TaskID == "" {
		a.statusbar.SetError("J: this freelancer has no argus task to adopt")
		return
	}
	project, worktree := "", ""
	if t, err := a.db.Get(r.TaskID); err == nil && t != nil {
		project, worktree = t.Project, t.Worktree
	}
	orchs, err := a.heraAdoptOps.ListActiveOrchestrators()
	if err != nil {
		a.statusbar.SetError("Adopt failed: " + err.Error())
		return
	}
	if len(orchs) == 0 {
		a.statusbar.SetError("J: no active coordinators to adopt into — create one with hera_new_orchestrator first")
		return
	}
	name, taskID := r.Name, r.TaskID
	a.openHeraOrchPicker(fmt.Sprintf("Adopt %q into…", name), orchs, func(o *db.HeraOrchestrator) {
		if _, err := a.heraAdoptOps.AdoptTaskIntoOrchestrator(hera.AdoptInput{
			ArgusTaskID:    taskID,
			OrchestratorID: o.ID,
			RoleName:       name,
			ArgusProject:   project,
			WorktreePath:   worktree,
		}); err != nil {
			a.statusbar.SetError("Adopt failed: " + err.Error())
			return
		}
		a.heraRefresh()
	})
}

// heraDetachSentinel is a synthetic picker row prepended to the `J` coordinator
// picker. Selecting it detaches the coordinator to top-level (un-nests it)
// instead of re-parenting under a target. It is distinguished by POINTER
// identity (never by ID/name), so it can never collide with a real orchestrator.
var heraDetachSentinel = &db.HeraOrchestrator{Name: "— Detach (make top-level) —"}

// heraAdoptCoordinator opens the orchestrator picker for a coordinator. The
// picker always offers a detach-to-top-level sentinel at the TOP, followed by
// the OTHER active orchestrators as re-parent targets. Picking the sentinel
// detaches (un-nests) the coordinator; picking a target re-parents it.
// Descendant cycles are rejected authoritatively by ReparentCoordinator; detach
// is idempotent (already-top-level → clean no-op). The picker always opens for a
// coordinator (the detach option is always available), so there is no
// "no eligible target" bail on this path.
func (a *App) heraAdoptCoordinator(childOrchID int64, name, coordTaskID string) {
	if coordTaskID != "" && a.graduationPendingBlocked(coordTaskID, "adopt") {
		return
	}
	project := ""
	if coordTaskID != "" {
		if t, err := a.db.Get(coordTaskID); err == nil && t != nil {
			project = t.Project
		}
	}
	orchs, err := a.heraAdoptOps.ListActiveOrchestrators()
	if err != nil {
		a.statusbar.SetError("Adopt failed: " + err.Error())
		return
	}
	// Detach sentinel first (always offered), then the re-parent targets.
	targets := make([]*db.HeraOrchestrator, 0, len(orchs)+1)
	targets = append(targets, heraDetachSentinel)
	for _, o := range orchs {
		if o.ID != childOrchID {
			targets = append(targets, o)
		}
	}
	a.openHeraOrchPicker(fmt.Sprintf("Adopt coordinator %q under… (or detach)", name), targets, func(o *db.HeraOrchestrator) {
		if o == heraDetachSentinel {
			if _, err := a.heraAdoptOps.DetachCoordinator(childOrchID); err != nil {
				a.statusbar.SetError("Detach failed: " + err.Error())
				return
			}
			a.heraRefresh()
			return
		}
		if _, err := a.heraAdoptOps.ReparentCoordinator(hera.ReparentInput{
			ChildOrchestratorID:  childOrchID,
			CoordTaskID:          coordTaskID,
			ParentOrchestratorID: o.ID,
			RoleName:             name,
			ArgusProject:         project,
		}); err != nil {
			a.statusbar.SetError("Adopt failed: " + err.Error())
			return
		}
		a.heraRefresh()
	})
}

// openHeraOrchPicker shows the `J` orchestrator picker; pick is called with the
// chosen orchestrator on Enter (Esc cancels with no change).
func (a *App) openHeraOrchPicker(title string, orchs []*db.HeraOrchestrator, pick func(*db.HeraOrchestrator)) {
	a.heraOrchPicker = NewOrchPickerModal(title, orchs)
	a.heraOrchPickerPick = pick
	a.mode = modeHeraOrchPicker
	a.pages.AddPage("heraorchpicker", a.heraOrchPicker, true, true)
	a.pages.SwitchToPage("heraorchpicker")
	a.tapp.SetFocus(a.heraOrchPicker)
}

func (a *App) handleHeraOrchPickerKey(event *tcell.EventKey) {
	a.heraOrchPicker.InputHandler()(event, func(tview.Primitive) {})
	if a.heraOrchPicker.Canceled() {
		a.closeHeraOrchPicker()
		return
	}
	if a.heraOrchPicker.Selected() {
		chosen := a.heraOrchPicker.SelectedOrch()
		pick := a.heraOrchPickerPick
		a.closeHeraOrchPicker()
		if pick != nil && chosen != nil {
			pick(chosen)
		}
	}
}

func (a *App) closeHeraOrchPicker() {
	a.mode = modeTaskList
	a.heraOrchPicker = nil
	a.heraOrchPickerPick = nil
	a.pages.RemovePage("heraorchpicker")
	a.pages.SwitchToPage("hera")
	a.tapp.SetFocus(a.heraPage)
}

// --- modal plumbing ---------------------------------------------------------

// openHeraInput shows a single-field input modal (rename / spawn prompt). submit
// is called with the trimmed value on Enter; an empty value re-prompts.
func (a *App) openHeraInput(title, initial string, submit func(string)) {
	a.heraInputModal = NewInputForm(title, initial)
	a.heraInputSubmit = submit
	a.heraInputReturn = nil
	a.heraInputUnder = a.mode
	a.mode = modeHeraInput
	a.pages.AddPage("herainput", a.heraInputModal, true, true)
	a.pages.SwitchToPage("herainput")
	a.tapp.SetFocus(a.heraInputModal)
}

func (a *App) handleHeraInputKey(event *tcell.EventKey) {
	a.heraInputModal.HandleKey(event)
	if a.heraInputModal.Canceled() {
		a.closeHeraInput()
		return
	}
	if a.heraInputModal.Done() {
		val := strings.TrimSpace(a.heraInputModal.Name())
		if val == "" {
			a.heraInputModal.ResetDone()
			a.heraInputModal.SetError("Cannot be empty")
			return
		}
		submit := a.heraInputSubmit
		a.closeHeraInput()
		if submit != nil {
			submit(val)
		}
	}
}

func (a *App) closeHeraInput() {
	a.mode = modeTaskList
	a.heraInputModal = nil
	a.heraInputSubmit = nil
	a.pages.RemovePage("herainput")
	if back := a.heraInputReturn; back != nil {
		a.heraInputReturn = nil
		back()
		return
	}
	a.pages.SwitchToPage("hera")
	a.tapp.SetFocus(a.heraPage)
}

// openHeraConfirm shows a y/N confirm; do runs on accept.
func (a *App) openHeraConfirm(title, message string, do func()) {
	a.openHeraConfirmChoice(title, message, do, nil)
}

// openHeraConfirmChoice is openHeraConfirm's sibling for a y/n DECISION with a
// meaningful action on BOTH outcomes — Stage 5's per-branch stacked-branch
// review (heraReviewStackedBranchesStep) runs a distinct step on decline
// (record the exclusion, then advance to the next branch) instead of the
// plain no-op every openHeraConfirm caller relies on. onNo may be nil (that
// is exactly openHeraConfirm's own behavior).
func (a *App) openHeraConfirmChoice(title, message string, onYes, onNo func()) {
	a.heraConfirmModal = modal.NewConfirmModal(title, message)
	a.heraConfirmDo = onYes
	a.heraConfirmOnCancel = onNo
	a.mode = modeHeraConfirm
	a.pages.AddPage("heraconfirm", a.heraConfirmModal, true, true)
	a.pages.SwitchToPage("heraconfirm")
	a.tapp.SetFocus(a.heraConfirmModal)
}

func (a *App) handleHeraConfirmKey(event *tcell.EventKey) {
	a.heraConfirmModal.InputHandler()(event, func(tview.Primitive) {})
	if a.heraConfirmModal.Confirmed() {
		do := a.heraConfirmDo
		a.closeHeraConfirm()
		if do != nil {
			do()
		}
		return
	}
	if a.heraConfirmModal.Canceled() {
		onCancel := a.heraConfirmOnCancel
		uxlog.Log("[hera-view] confirm canceled")
		a.closeHeraConfirm()
		if onCancel != nil {
			onCancel()
		}
	}
}

func (a *App) closeHeraConfirm() {
	a.mode = modeTaskList
	a.heraConfirmModal = nil
	a.heraConfirmDo = nil
	a.heraConfirmOnCancel = nil
	a.pages.RemovePage("heraconfirm")
	if a.heraConfirmReturnTasks {
		// Opened from the Tasks tab (graduation-pending escape): go back there.
		a.heraConfirmReturnTasks = false
		a.showTasksPage()
		a.tapp.SetFocus(a.tasklist)
		return
	}
	a.pages.SwitchToPage("hera")
	a.tapp.SetFocus(a.heraPage)
}

// heraSelName returns a human label for the selected row (for modal titles).
func heraSelName(sel hera.Selection) string {
	if sel.Role != nil {
		return "role " + sel.Role.Name
	}
	if sel.Orch != nil {
		return "orchestrator " + sel.Orch.Name
	}
	return "selection"
}

// graduationPendingBlocked reports whether taskID is a graduate whose restart
// is still pending; if so it logs and flashes a notice and the caller must
// abandon the destructive flow BEFORE any side effect. Remote mode (no local
// DB) cannot see the marker; the daemon refuses at its own choke points.
func (a *App) graduationPendingBlocked(taskID, what string) bool {
	if !a.graduationPendingQuiet(taskID) {
		return false
	}
	uxlog.Log("[resident] tui %s refused task=%s: graduation pending", what, taskID)
	a.flashNotice(db.ErrGraduationPending.Error())
	return true
}

// graduationPendingErr reports whether err is the graduation-pending refusal,
// from either store: the local db sentinel, or (remote mode) the daemon's 409
// carrying the sentinel's text — the apiclient error never wraps the sentinel.
func graduationPendingErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, db.ErrGraduationPending) {
		return true
	}
	var ae *apiclient.Error
	return errors.As(err, &ae) && ae.Status == http.StatusConflict &&
		strings.Contains(ae.Message, "graduation restart pending")
}

// graduationPendingQuiet is graduationPendingBlocked without the notice/log
// (for automatic paths such as the size-drift kick that must not spam).
func (a *App) graduationPendingQuiet(taskID string) bool {
	p, ok := a.db.(interface{ GraduationPending(string) bool })
	return ok && taskID != "" && p.GraduationPending(taskID)
}

// graduationPendingAny reports whether any of the task IDs is a pending
// graduate. Whole-operation pre-scan: bulk flows (cascade nuke, clear archive)
// call it BEFORE any side effect so they refuse as a whole instead of
// half-executing around the one protected role.
func (a *App) graduationPendingAny(taskIDs []string, what string) bool {
	for _, id := range taskIDs {
		if id != "" && a.graduationPendingBlocked(id, what) {
			return true
		}
	}
	return false
}

// subtreeTaskIDs lists every role task id in a nuke subtree.
func subtreeTaskIDs(subtree []*hera.OrchView) []string {
	var ids []string
	for _, o := range subtree {
		for i := range o.Roles {
			ids = append(ids, o.Roles[i].TaskID)
		}
	}
	return ids
}

// graduationPendingEscape is the human's deliberate way out of the
// graduation-pending refusal for a SINGLE task (delete / archive / nuke of one
// role). It refuses (notice) and, in local mode only, offers a two-step
// confirmation to abandon the pending restart; only after the second explicit
// confirmation is the marker cleared and proceed() re-run. Cancel at either
// step changes nothing. Remote mode (store lacks AbandonGraduationPending)
// keeps the plain refusal. Never exposed over MCP/REST. Returns true when the
// caller must stop (always, when a graduation is pending).
func (a *App) graduationPendingEscape(taskID, what string, tasksTab bool, proceed func()) bool {
	if !a.graduationPendingBlocked(taskID, what) {
		return false
	}
	ab, ok := a.db.(interface{ AbandonGraduationPending(string) error })
	if !ok || proceed == nil {
		return true
	}
	a.heraConfirmReturnTasks = tasksTab
	a.openHeraConfirm("Graduation restart still pending",
		"This graduate's restart has not happened yet. Deleting or archiving it now would drop that pending restart. Abandon the pending restart and continue?",
		func() {
			a.heraConfirmReturnTasks = tasksTab
			a.openHeraConfirm("Really abandon the pending restart?",
				"Second confirmation: the graduation restart is abandoned for good and "+what+" proceeds. This cannot be undone.",
				func() {
					if err := ab.AbandonGraduationPending(taskID); err != nil {
						uxlog.Log("[resident] tui abandon pending graduation task=%s failed: %v", taskID, err)
						a.statusbar.SetError("Abandon pending restart failed: " + err.Error())
						return
					}
					uxlog.Log("[resident] tui abandoned pending graduation restart task=%s (%s)", taskID, what)
					proceed()
				})
		})
	return true
}
