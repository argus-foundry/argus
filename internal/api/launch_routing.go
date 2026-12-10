package api

import (
	"net/http"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
)

func (s *Server) handleLaunchPreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := agent.PreviewLaunchRoute(s.db, &model.Task{Backend: q.Get("backend"), Project: q.Get("project"), Model: q.Get("model"),
		Account: q.Get("account"), Archetype: q.Get("archetype"), Profile: q.Get("profile")}, s.db.Config(), time.Now())
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "could not preview launch routing", err)
		return
	}
	writeLaunchProjection(w, p)
}

func (s *Server) handleLaunchPolicies(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"policies": agent.LaunchPolicyStatuses(s.db, s.db.Config(), time.Now())})
}

func (s *Server) handleTaskLaunchRoute(w http.ResponseWriter, r *http.Request) {
	task, err := s.db.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "task not found", nil)
		return
	}
	p, err := agent.AppliedLaunchRoute(s.db, task)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not read last launch decision", nil)
		return
	}
	writeLaunchProjection(w, p)
}

func writeLaunchProjection(w http.ResponseWriter, p launchrouting.Projection) {
	// The selected configuration and observed runtime model are not the same.
	w.Header().Set("Cache-Control", "no-store")
	if p.State != "" {
		p.Message = launchrouting.Summary(p)
	}
	writeJSON(w, http.StatusOK, p)
}
