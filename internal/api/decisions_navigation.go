package api

import (
	"net/http"
	"slices"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

func (s *Server) decisionNavigation() ([]heramodel.BoardCoordinator, error) {
	rows, err := s.decisionBoardRows()
	if err != nil {
		return nil, err
	}
	counts, err := s.board.HeraBoardOpenCounts()
	if err != nil {
		return nil, err
	}
	for n := range rows {
		count := counts[rows[n].RoleID]
		rows[n].Deferred = count.Deferred
		rows[n].Decisions = count.Decisions
		rows[n].FYIs = count.FYIs
		rows[n].Actions = count.Actions
		rows[n].Returned = count.Returned
		rows[n].Todos = count.Todos
		rows[n].Tasks = count.Tasks
		rows[n].ReadyActions = count.ReadyActions
		rows[n].Blocking = s.board.HeraBoardRailBlockers(rows[n].RoleID)
	}
	return rows, nil
}

func (s *Server) decisionBoardRows() ([]heramodel.BoardCoordinator, error) {
	// Read solo owners first. A role promoted between the reads then appears
	// on both sides of the snapshot, where it can be deduplicated by ID.
	tasks, err := s.board.ListHeraTaskBoardOwners()
	if err != nil {
		return nil, err
	}
	m, err := heramodel.BuildModel(struct{ heraRosterReader }{s.db}, nil, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	rows := m.BoardNavigation()
	teams := make(map[int64]bool, len(rows))
	for _, row := range rows {
		teams[row.RoleID] = true
	}
	for _, task := range tasks {
		if !teams[task.RoleID] {
			rows = append(rows, heramodel.BoardCoordinator{RoleID: task.RoleID, OwnerKind: "task", TaskName: task.Name})
		}
	}
	return rows, nil
}

func (s *Server) decisionVisible(role int64) (bool, error) {
	rows, err := s.decisionBoardRows()
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.RoleID == role {
			return true, nil
		}
	}
	return false, nil
}

func decisionReadAccess(r *http.Request) bool {
	origin := authOrigin(r)
	return origin == "master" || origin == "device"
}

func (s *Server) handleDecisionNavigation(w http.ResponseWriter, r *http.Request) {
	if !decisionReadAccess(r) {
		writeErr(w, 403, "board access required", nil)
		return
	}
	rows, err := s.decisionNavigation()
	if err != nil {
		uxlog.Log("[decide] navigation failed")
		writeErr(w, 500, "boards unavailable", nil)
		return
	}
	uxlog.Log("[decide] navigation count=%d", len(rows))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"roles": rows})
}

func (s *Server) handleDecisionCounts(w http.ResponseWriter, r *http.Request) {
	if origin := authOrigin(r); origin != "master" && origin != "device" {
		writeErr(w, 403, "master or device token required", nil)
		return
	}
	rows, err := s.decisionNavigation()
	if err != nil {
		uxlog.Log("[decide] counts failed")
		writeErr(w, 500, "boards unavailable", nil)
		return
	}
	decisions, fyis, actions, todos, tasks := 0, 0, 0, 0, 0
	readyActions, blocking := 0, 0
	for _, row := range rows {
		decisions += row.Decisions
		fyis += row.FYIs
		actions += row.Actions
		todos += row.Todos
		tasks += row.Tasks
		readyActions += row.ReadyActions
		blocking += row.Blocking
	}
	uxlog.Log("[decide] counts roles=%d decisions=%d fyis=%d blocking=%d", len(rows), decisions, fyis, blocking)
	w.Header().Set("Cache-Control", "no-store")
	out := map[string]any{"roles": rows, "decisions": decisions, "fyis": fyis, "actions": actions, "todos": todos, "tasks": tasks, "ready_actions": readyActions, "total": decisions + fyis + readyActions}
	if blocking > 0 {
		out["blocking"] = blocking
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleDecideItems(w http.ResponseWriter, r *http.Request) {
	includeFinished := r.URL.Query().Get("include_finished_tasks") == "true"
	role, ok := s.decisionRole(w, r)
	if !ok {
		if includeFinished {
			uxlog.Log("[board] Decide finished task read skipped: scope denied")
		}
		return
	}
	items, err := s.board.ListHeraBoardDecideItems(role, includeFinished)
	if err != nil {
		uxlog.Log("[board] Decide read failed role=%d include_finished=%t", role, includeFinished)
		writeErr(w, 500, "board unavailable", nil)
		return
	}
	coord, err := s.db.HeraRole(role)
	if err != nil {
		writeErr(w, 500, "board unavailable", nil)
		return
	}
	orch, err := s.db.HeraOrchestrator(coord.OrchestratorID)
	if err != nil {
		writeErr(w, 500, "board unavailable", nil)
		return
	}
	decisions, fyis, actions, todos, tasks := 0, 0, 0, 0, 0
	deferred, finished, stale, unavailable := 0, 0, 0, 0
	visible := items[:0]
	for _, item := range items {
		if !item.Resolved && item.DeferredAt != nil {
			deferred++
			if r.URL.Query().Get("include_deferred") != "true" {
				continue
			}
		}
		visible = append(visible, item)
	}
	items = visible
	for _, item := range items {
		if item.Resolved {
			finished++
			continue
		}
		switch item.Kind {
		case "decision":
			decisions++
		case "fyi":
			fyis++
		case "action":
			if item.SentBack == nil && !item.TriggerPending {
				actions++
			}
		case "todo":
			if item.SentBack == nil {
				todos++
			}
		case db.HeraBoardKindTask:
			tasks++
			evidence := item.Task.Evidence
			if evidence.PRURL != "" {
				if !evidence.PRAvailable {
					unavailable++
				} else if !evidence.Fresh && evidence.PRState != "merged" {
					stale++
				}
			}
		}
	}
	// Preserve the existing response item order and use the shared task order.
	slices.SortStableFunc(items, func(a, b *db.HeraBoardItem) int {
		switch {
		case a.Kind == db.HeraBoardKindTask && b.Kind == db.HeraBoardKindTask:
			return db.CompareHeraBoardTasks(a, b)
		case a.Kind == db.HeraBoardKindTask:
			return 1
		case b.Kind == db.HeraBoardKindTask:
			return -1
		default:
			return 0
		}
	})
	uxlog.Log("[board] Decide read role=%d decisions=%d fyis=%d tasks=%d rows=%d include_finished=%t finished=%d stale_pr=%d unavailable_pr=%d", role, decisions, fyis, tasks, len(items), includeFinished, finished, stale, unavailable)
	w.Header().Set("Cache-Control", "no-store")
	out := map[string]any{"role_id": role, "orchestrator": orch.Name, "coordinator": coord.Name, "decisions": decisions, "fyis": fyis, "actions": actions, "todos": todos, "tasks": tasks, "deferred_count": deferred, "items": items}
	if orch.SoloTaskID != "" {
		task, err := s.db.Get(orch.SoloTaskID)
		if err != nil || task.Archived {
			writeCodedErr(w, 403, "board_not_visible", "Task board is unavailable")
			return
		}
		out["owner_kind"], out["task_name"] = "task", task.Name
		out["orchestrator"], out["coordinator"] = "", ""
	}
	writeJSON(w, 200, out)
}
