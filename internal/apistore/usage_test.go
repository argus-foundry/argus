package apistore

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/argus-foundry/argus/internal/apiclient"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestProviderUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/api/usage" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, `{"claude":[{"name":"work","label":"Work","usage":{"five_hour_pct":0,"five_hour_resets_at":"2026-12-01T21:00:00Z"}}],"codex":{"weekly_pct":100}}`)
	}))
	t.Cleanup(srv.Close)
	store := New(apiclient.New(srv.URL, "test", apiclient.WithHTTPClient(srv.Client())))
	got, err := store.ProviderUsage(t.Context())
	testutil.NoError(t, err)
	zero := 0.0
	testutil.DeepEqual(t, got, model.ProviderUsage{
		Claude: []model.ClaudeUsageAccount{{Name: "work", Label: "Work", Usage: &model.ClaudeUsageWindows{
			FiveHourPct: &zero, FiveHourResetsAt: "2026-12-01T21:00:00Z",
		}}},
		Codex: &model.CodexUsageWindow{WeeklyPct: 100},
	})

	unauthorized := New(apiclient.New(srv.URL, "bad"))
	_, err = unauthorized.ProviderUsage(t.Context())
	testutil.True(t, apiclient.IsUnauthorized(err))
}
