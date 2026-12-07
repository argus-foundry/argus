package api

import (
	"log/slog"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// boardHint is notify.Decorator: it appends the board hint to Argus-originated
// text about to be typed into a session whose backend takes its hint that way.
// logged records it once the text is known to have arrived.
func (s *Server) boardHint(taskID, text string) (string, func()) {
	task, err := s.db.Get(taskID)
	if err != nil || task == nil {
		return text, func() {}
	}
	out, hint, err := agent.WithBoardHint(task, s.db.Config(), text, time.Now())
	if err != nil {
		slog.Debug("[board-hint] history unreadable", "task", taskID, "err", err)
		uxlog.Log("[board-hint] history unreadable task=%s: %v", taskID, err)
	}
	if hint == nil {
		return text, func() {}
	}
	return out, func() {
		uxlog.Log("[board-hint] task=%s via=delivery trigger=%s turns=%d away_minutes=%d", task.ID, hint.Trigger, hint.Turns, hint.AwayMinutes)
		// The daemon never initializes uxlog; slog is what reaches its log.
		slog.Info("[board-hint] attached", "task", task.ID, "via", "delivery", "trigger", hint.Trigger,
			"turns", hint.Turns, "away_minutes", hint.AwayMinutes)
	}
}
