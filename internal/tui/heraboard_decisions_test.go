package tui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestOpenBoardDecisions(t *testing.T) {
	for _, tc := range []struct {
		name           string
		enabled        bool
		status         int
		response, want string
		openedPath     string
	}{
		{"opens SQLite", true, 200, `{"path":"/decide?role=7","ticket":"secret-ticket"}`, "Decisions opened", "/decide?role=7#t=secret-ticket"},
		{"opens Takk", true, 200, `{"url":"/decide#ticket=secret-ticket&board=4"}`, "Decisions opened", "/decide#ticket=secret-ticket&board=4"},
		{"empty", true, 409, `{"code":"no_decisions"}`, "No open decisions", ""},
		{"disabled", false, 200, `{}`, "Turn the API on", ""},
		{"failure", true, 500, `{}`, "Could not open", ""},
		{"unavailable", true, 500, `{"code":"board_unavailable","error":"decisions unavailable"}`, "Board unavailable", ""},
		{"non-loopback", true, 503, `{"code":"decide_loopback_required"}`, "Decide requires a loopback Takk server", ""},
		{"bad legacy link", true, 200, `{"path":"https://evil","ticket":"s"}`, "Could not open", ""},
		{"bad Takk link", true, 200, `{"url":"//evil/decide#ticket=s"}`, "Could not open", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			d := testDB(t)
			testutil.NoError(t, d.SetConfigValue("api.enabled", fmt.Sprint(tc.enabled)))
			app := New(d, agent.NewRunner(nil), false)
			var opened string
			old := decideOpener
			decideOpener = func(url string) error { opened = url; return nil }
			t.Cleanup(func() { decideOpener = old })
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				testutil.Equal(t, r.URL.Path, "/api/hera/roles/7/board/decision-link")
				testutil.Equal(t, r.Header.Get("Authorization"), "Bearer fake")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.response)
			}))
			t.Cleanup(server.Close)
			app.maintenanceClientFactory = func() (*localMaintenanceClient, error) {
				return &localMaintenanceClient{baseURL: server.URL, token: "fake", hc: server.Client()}, nil
			}
			testutil.Contains(t, app.openBoardDecisions(7, 0), tc.want)
			if tc.openedPath != "" {
				testutil.Equal(t, opened, server.URL+tc.openedPath)
			} else {
				testutil.Equal(t, opened, "")
			}
			testutil.Equal(t, strings.Contains(app.openBoardDecisions(0, 0), "No open decisions"), true)
		})
	}
}
