package api

import (
	"net/http"

	"github.com/argus-foundry/argus/internal/providerusage"
	"github.com/argus-foundry/argus/internal/uxlog"
)

var cachedProviderUsage = providerusage.Cached

// handleUsage serves only the daemon's current cached readings. It never
// starts a provider probe or performs provider sign-in lookups.
func (s *Server) handleUsage(w http.ResponseWriter, _ *http.Request) {
	out := cachedProviderUsage(s.db.Config())
	uxlog.Log("[usage] cached provider snapshot: claude_accounts=%d codex_available=%t", len(out.Claude), out.Codex != nil)
	writeJSON(w, http.StatusOK, out)
}
