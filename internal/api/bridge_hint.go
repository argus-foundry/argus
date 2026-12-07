package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/argus-foundry/argus/internal/uxlog"
)

// bridgeHintReport is one board hint the argus-hint mod attached. Every field
// is an identifier or a number: no message text reaches the log.
type bridgeHintReport struct {
	SessionID   string `json:"session_id"`
	Trigger     string `json:"trigger"`
	Origin      string `json:"origin"`
	Turns       int    `json:"turns"`
	AwayMinutes int    `json:"away_minutes"`
}

var hintIdentRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (r bridgeHintReport) valid() bool {
	return (r.Trigger == "unanswered" || r.Trigger == "away") &&
		hintIdentRe.MatchString(r.SessionID) && hintIdentRe.MatchString(r.Origin) &&
		r.Turns >= 0 && r.AwayMinutes >= 0
}

// handleBridgeHint logs a board hint, for tuning `[board.hint]`.
func (s *Server) handleBridgeHint(w http.ResponseWriter, r *http.Request) {
	task, err := s.db.Get(r.PathValue("id"))
	if err != nil || task == nil {
		writeErr(w, http.StatusNotFound, "task not found", nil)
		return
	}
	var req bridgeHintReport
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || !req.valid() {
		writeErr(w, http.StatusBadRequest, "invalid board hint report", err)
		return
	}
	uxlog.Log("[board-hint] task=%s session=%s trigger=%s origin=%s turns=%d away_minutes=%d",
		task.ID, req.SessionID, req.Trigger, req.Origin, req.Turns, req.AwayMinutes)
	// The daemon never initializes uxlog; slog is what reaches its log.
	//nolint:gosec // G706: validated identifiers, encoded as slog attributes.
	slog.Info("[board-hint] attached", "task", task.ID, "session", req.SessionID, "trigger", req.Trigger,
		"origin", req.Origin, "turns", req.Turns, "away_minutes", req.AwayMinutes)
	w.WriteHeader(http.StatusNoContent)
}
