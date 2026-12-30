package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/argus-foundry/argus/internal/mcp"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestMCPProjectCreateVisibleOnAPI(t *testing.T) {
	srv, d := testServer(t)
	mcpSrv := mcp.New(d, 0, "")
	mcpSrv.SetProjectManager(d)

	dir := t.TempDir()
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	body, err := json.Marshal(mcp.Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  mustRaw(t, mcp.ToolCallParams{Name: "project_create", Arguments: mustRaw(t, map[string]string{"name": "holyarrs", "path": dir})}),
	})
	testutil.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mcpSrv.ServeHTTP(w, req)
	testutil.Equal(t, w.Code, http.StatusOK)
	testutil.Contains(t, w.Body.String(), "holyarrs")

	handler := authMiddleware(srv.token, d, nil, srv.routes())
	list := httptest.NewRecorder()
	handler.ServeHTTP(list, authedReq("GET", "/api/projects", ""))
	testutil.Equal(t, list.Code, http.StatusOK)
	testutil.Contains(t, list.Body.String(), "holyarrs")

	full := httptest.NewRecorder()
	handler.ServeHTTP(full, authedReq("GET", "/api/projects/full", ""))
	testutil.Equal(t, full.Code, http.StatusOK)
	testutil.Contains(t, full.Body.String(), dir)
}

func mustRaw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	testutil.NoError(t, err)
	return b
}
