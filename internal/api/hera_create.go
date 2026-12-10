package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// heraCreateOrchReq is the POST /api/hera/orchestrators body.
type heraCreateOrchReq struct {
	Project string `json:"project"`
	Prompt  string `json:"prompt"`
	Name    string `json:"name"`
	Backend string `json:"backend"`
	Model   string `json:"model"`
	Account string `json:"account"`
	Branch  string `json:"branch"`
}

// handleHeraCreateOrch starts a new top-level coordinator, the REST form of the
// TUI's `n` key. Both go through agent.SpawnHeraCoordinator, which owns the
// orientation wrapping, name de-collision and full unwind on failure.
func (s *Server) handleHeraCreateOrch(w http.ResponseWriter, r *http.Request) {
	if origin := authOrigin(r); origin != "master" && origin != "device" {
		writeErr(w, http.StatusForbidden, "master or device token required", nil)
		return
	}
	var req heraCreateOrchReq
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON", err)
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Project == "" || req.Prompt == "" {
		writeErr(w, http.StatusBadRequest, "project and prompt are required", nil)
		return
	}
	if _, ok := s.db.Config().Projects[req.Project]; !ok {
		writeErr(w, http.StatusBadRequest, "unknown project", nil)
		return
	}
	if err := s.validateBackend(req.Backend); err != nil {
		writeErr(w, http.StatusBadRequest, "", err)
		return
	}
	if err := s.validateAccount(req.Account, req.Backend); err != nil {
		writeErr(w, http.StatusBadRequest, "", err)
		return
	}

	base := strings.TrimSpace(req.Name)
	if base != "" {
		base = agent.SafeName(base)
	} else {
		base = agent.DeriveHeraWorkerName(req.Prompt)
	}
	uxlog.Log("[api] new coordinator: base=%s project=%s", base, req.Project)
	res, err := agent.SpawnHeraCoordinator(s.db, s.runner, agent.HeraCoordinatorSpawnInput{
		OrchestratorBaseName: base,
		RolePrompt:           req.Prompt,
		Project:              req.Project,
		Branch:               strings.TrimSpace(req.Branch),
		Backend:              req.Backend,
		Account:              req.Account,
		Model:                strings.TrimSpace(req.Model),
	})
	if err != nil {
		uxlog.Log("[api] new coordinator failed: base=%s project=%s: %v", base, req.Project, err)
		if writeModelNotAllowed(w, err) {
			return
		}
		status := http.StatusInternalServerError
		if errors.Is(err, agent.ErrAccount) {
			status = http.StatusBadRequest
		}
		writeErr(w, status, "", err)
		return
	}
	uxlog.Log("[api] new coordinator ok: orch=%s role=%d task=%s start_pending=%t", res.Orchestrator.Name, res.Role.ID, res.Task.ID, res.StartPending)
	writeJSON(w, http.StatusCreated, map[string]any{
		"orchestrator_id": res.Orchestrator.ID,
		"role_id":         res.Role.ID,
		"task_id":         res.Task.ID,
		"name":            res.Orchestrator.Name,
		"start_pending":   res.StartPending,
	})
}
