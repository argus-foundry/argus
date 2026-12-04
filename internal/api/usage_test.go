package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/argus-foundry/argus/internal/claudeaccount"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHandleUsageReturnsCachedWindowsWithoutAuthLookups(t *testing.T) {
	zero := 0.0
	snapshot := model.ProviderUsage{
		Claude: []model.ClaudeUsageAccount{
			{Name: "default", Label: "default"},
			{Name: "work", Label: "Work", Usage: &model.ClaudeUsageWindows{FiveHourPct: &zero}},
		},
		Codex: &model.CodexUsageWindow{WeeklyPct: 100},
	}
	old := cachedProviderUsage
	reads := 0
	cachedProviderUsage = func(cfg config.Config) model.ProviderUsage {
		testutil.True(t, slices.Contains(cfg.AccountNamesFor("claude"), "work"))
		reads++
		return snapshot
	}
	t.Cleanup(func() { cachedProviderUsage = old })

	claudeLookups, codexLookups := 0, 0
	stubAuth(t, func(context.Context, string) (claudeaccount.Status, error) {
		claudeLookups++
		return claudeaccount.Status{}, nil
	})
	stubCodexLogin(t, func(context.Context, string) (bool, error) {
		codexLookups++
		return false, nil
	})

	srv, d := accountsServer(t, twoAccountsTOML)
	handler := authMiddleware("test-token", d, nil, srv.routes())
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/usage", nil))
	testutil.Equal(t, w.Code, http.StatusUnauthorized)
	testutil.Equal(t, reads, 0)

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, authedReq("GET", "/api/usage", ""))
	testutil.Equal(t, w.Code, http.StatusOK)
	testutil.Contains(t, w.Body.String(), `"five_hour_pct":0`)
	testutil.Contains(t, w.Body.String(), `"weekly_pct":100`)
	var got model.ProviderUsage
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	testutil.DeepEqual(t, got, snapshot)
	testutil.Equal(t, reads, 1)
	testutil.Equal(t, claudeLookups, 0)
	testutil.Equal(t, codexLookups, 0)
}

func TestHandleUsageRepresentsMissingSnapshots(t *testing.T) {
	old := cachedProviderUsage
	cachedProviderUsage = func(config.Config) model.ProviderUsage {
		return model.ProviderUsage{Claude: []model.ClaudeUsageAccount{{Name: "default", Label: "default"}}}
	}
	t.Cleanup(func() { cachedProviderUsage = old })

	srv, _ := accountsServer(t, twoAccountsTOML)
	w := httptest.NewRecorder()
	srv.routes().ServeHTTP(w, authedReq("GET", "/api/usage", ""))
	testutil.Equal(t, w.Code, http.StatusOK)
	var got model.ProviderUsage
	testutil.Contains(t, w.Body.String(), `"codex":null`)
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	testutil.Nil(t, got.Codex)
	testutil.Equal(t, len(got.Claude), 1)
	testutil.Nil(t, got.Claude[0].Usage)
}
