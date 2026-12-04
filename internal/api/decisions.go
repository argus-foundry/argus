package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

func decodeDecisionJSON(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeJSON(w, 400, map[string]string{"code": "invalid_request", "error": "invalid decision request"})
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeJSON(w, 400, map[string]string{"code": "invalid_request", "error": "expected one JSON value"})
		return false
	}
	return true
}

func (s *Server) decisionRole(w http.ResponseWriter, r *http.Request) (int64, bool) {
	role, err := strconv.ParseInt(r.PathValue("role_id"), 10, 64)
	if err != nil || role <= 0 {
		writeErr(w, 400, "invalid role id", nil)
		return 0, false
	}
	origin := authOrigin(r)
	if origin != "master" && origin != "device" {
		writeErr(w, 403, "decision access required", nil)
		return 0, false
	}
	entry, err := s.db.HeraRole(role)
	if err != nil {
		if errors.Is(err, db.ErrHeraNotFound) {
			writeCodedErr(w, 404, "board_item_not_found", "board coordinator not found")
		} else {
			uxlog.Log("[decide] role lookup failed role=%d", role)
			writeCodedErr(w, 500, "board_unavailable", "board unavailable")
		}
		return 0, false
	}
	if entry.Kind != db.HeraKindCoordinator {
		writeCodedErr(w, 400, "invalid_request", "decisions require a coordinator")
		return 0, false
	}
	visible, err := s.decisionVisible(role)
	if err != nil {
		uxlog.Log("[decide] visibility failed role=%d", role)
		writeCodedErr(w, 500, "board_unavailable", "board unavailable")
		return 0, false
	}
	if !visible {
		uxlog.Log("[decide] visibility refused role=%d", role)
		writeCodedErr(w, 403, "board_not_visible", "Coordinator is hidden, archived or unavailable in the Hera rail")
		return 0, false
	}
	return role, true
}
func (s *Server) openDecisions(role int64) ([]*db.HeraBoardItem, error) {
	items, err := s.board.ListHeraBoardItems(role, false)
	if err != nil {
		return nil, err
	}
	out := make([]*db.HeraBoardItem, 0)
	for _, i := range items {
		if i.Kind == "decision" && i.DeferredAt == nil {
			out = append(out, i)
		}
	}
	return out, nil
}

func (s *Server) handleDecisionLink(w http.ResponseWriter, r *http.Request) {
	if origin := authOrigin(r); origin != "master" && origin != "device" {
		writeErr(w, 403, "master or device token required", nil)
		return
	}
	role, ok := s.decisionRole(w, r)
	if !ok {
		return
	}
	var p struct {
		Focus int64 `json:"focus_item_id"`
	}
	if r.ContentLength != 0 && !decodeDecisionJSON(w, r, &p, 2048) {
		return
	}
	s.mintTakkDecisionLink(w, r, role, p.Focus)
}

func (s *Server) handleDecisions(w http.ResponseWriter, r *http.Request) {
	role, ok := s.decisionRole(w, r)
	if !ok {
		return
	}
	items, err := s.openDecisions(role)
	if err != nil {
		uxlog.Log("[decide] read failed role=%d", role)
		writeErr(w, 500, "decisions unavailable", nil)
		return
	}
	uxlog.Log("[decide] read role=%d count=%d", role, len(items))
	w.Header().Set("Cache-Control", "no-store")
	coordinator, err := s.db.HeraRole(role)
	if err != nil {
		writeErr(w, 500, "board unavailable", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"role_id": role, "coordinator": coordinator.Name, "items": items})
}
func (s *Server) handleDecisionAnswers(w http.ResponseWriter, r *http.Request) {
	role, ok := s.decisionRole(w, r)
	if !ok {
		return
	}
	var p struct {
		Answers []db.HeraBoardAnswer `json:"answers"`
	}
	if !decodeDecisionJSON(w, r, &p, boardResponseBodyMaxBytes) {
		return
	}
	valid := len(p.Answers) > 0 && len(p.Answers) <= 16
	seen := map[int64]bool{}
	ids := map[string]bool{}
	for _, a := range p.Answers {
		durable := a.ActionID != "" || a.Action == "comment" || len(a.Annotations) > 0
		if seen[a.ItemID] || a.ItemID <= 0 || a.ExpectedUpdatedAt.IsZero() || len(a.Note) > 4096 || !db.ValidBoardAnnotationEnvelope(a.Annotations) || (durable && (!fyiActionID.MatchString(a.ActionID) || ids[a.ActionID])) {
			valid = false
		}
		seen[a.ItemID] = true
		if durable {
			ids[a.ActionID] = true
		}
	}
	if !valid {
		uxlog.Log("[decide] invalid answer envelope role=%d", role)
		writeJSON(w, 400, map[string]string{"code": "invalid_request", "error": "answers require 1-16 unique items, revisions, notes up to 4 KiB, and at most 20 valid annotations; feedback requires a unique action_id"})
		return
	}
	results, err := s.board.AnswerHeraBoardItems(role, p.Answers)
	if errors.Is(err, db.ErrHeraBoardNotFound) {
		writeCodedErr(w, 403, "board_not_visible", "Task board is unavailable")
		return
	}
	if err != nil {
		uxlog.Log("[decide] answers failed role=%d", role)
		writeErr(w, 500, "answers unavailable", nil)
		return
	}
	count, _, err := s.board.HeraBoardUnread(role)
	if err != nil {
		writeErr(w, 500, "board unavailable", nil)
		return
	}
	uxlog.Log("[decide] answers role=%d count=%d", role, len(results))
	for _, result := range results {
		uxlog.Log("[decide] answer role=%d item=%d outcome=%s", role, result.ItemID, result.Outcome)
	}
	writeJSON(w, 200, map[string]any{"results": results, "unread_count": count})
}
