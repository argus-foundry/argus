package api

import (
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

func (s *Server) handleDecisionEvents(w http.ResponseWriter, r *http.Request) {
	if authOrigin(r) != "rail-board" {
		writeErr(w, http.StatusForbidden, "decision session required", nil)
		return
	}
	entry, ok := s.decisions.credential(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), false)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "decision session expired", nil)
		return
	}

	// Subscribe before the initial signal so a commit during catch-up
	// schedules another read. Board identity and payload stay server-side.
	ch, unsubscribe := s.eventBus.subscribe()
	defer unsubscribe()
	expiry := time.NewTimer(entry.expires.Sub(s.decisions.clock()))
	defer expiry.Stop()
	// Rail-only mutations and dropped bus events also need a catch-up.
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	controller := http.NewResponseController(w)
	invalidate := func() bool {
		_, err := io.WriteString(w, "event: invalidate\ndata: {}\n\n")
		if err == nil {
			err = controller.Flush()
		}
		if err != nil {
			uxlog.Log("[decide] live stream write failed: %v", err)
		}
		return err == nil
	}
	uxlog.Log("[decide] live stream opened")
	defer uxlog.Log("[decide] live stream closed")
	if !invalidate() {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-expiry.C:
			return
		case <-heartbeat.C:
			if !invalidate() {
				return
			}
		case event := <-ch:
			switch event.Type {
			case model.EventTypeHeraBoardChanged, model.EventTypeTaskRenamed, model.EventTypeTaskArchived, model.EventTypeTaskDeleted:
				if !invalidate() {
					return
				}
			}
		}
	}
}
