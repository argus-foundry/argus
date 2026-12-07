package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

func TestBridgeHintReport(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ux.log")
	testutil.NoError(t, uxlog.Init(logPath))
	t.Cleanup(uxlog.Close)
	s, _, task := bridgeAuthorityServer(t)

	post := func(id, body string) int {
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, authedReq("POST", "/api/tasks/"+id+"/bridge/hint", body))
		return w.Code
	}
	const good = `{"session_id":"9ad9a315-34eb","trigger":"away","origin":"composer","turns":3,"away_minutes":10}`

	testutil.Equal(t, post(task.ID, good), 204)
	testutil.Equal(t, post("nope", good), 404)
	for name, body := range map[string]string{
		"unknown trigger":  `{"session_id":"s","trigger":"merge it now","origin":"plugin"}`,
		"text as session":  `{"session_id":"merge it now","trigger":"away","origin":"plugin"}`,
		"text as origin":   `{"session_id":"s","trigger":"away","origin":"merge it now"}`,
		"negative minutes": `{"session_id":"s","trigger":"away","origin":"plugin","away_minutes":-1}`,
		"not json":         `merge it now`,
		"too large":        `{"session_id":"` + strings.Repeat("a", 2000) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			testutil.Equal(t, post(task.ID, body), 400)
		})
	}

	b, err := os.ReadFile(logPath)
	testutil.NoError(t, err)
	testutil.Contains(t, string(b), "[board-hint] task="+task.ID+" session=9ad9a315-34eb trigger=away origin=composer turns=3 away_minutes=10")
	testutil.Equal(t, strings.Count(string(b), "[board-hint]"), 1)
	testutil.False(t, strings.Contains(string(b), "merge it now"))
}
