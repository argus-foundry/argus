package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// createOrchFixture wires a real git repo project and a harmless backend so the
// spawn primitive runs end to end under a temp HOME.
func createOrchFixture(t *testing.T) (*Server, *db.DB) {
	t.Helper()
	srv, d := testServer(t)
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		c := exec.Command("git", args...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	testutil.NoError(t, os.WriteFile(filepath.Join(repo, "f"), []byte("x"), 0o600))
	testutil.NoError(t, d.SetBackend("test", config.Backend{Command: "sleep 30"}))
	testutil.NoError(t, d.SetProject("proj", config.Project{Path: repo, Branch: "HEAD", Backend: "test"}))
	runner := agent.NewRunner(nil)
	srv.runner = runner
	t.Cleanup(runner.StopAll)
	return srv, d
}

func postOrch(srv *Server, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	srv.routes().ServeHTTP(w, req)
	return w
}

func TestHandleHeraCreateOrch(t *testing.T) {
	srv, d := createOrchFixture(t)
	_, err := d.CreateHeraOrchestrator("ship-it", "")
	testutil.NoError(t, err)

	w := postOrch(srv, deviceReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"Ship the thing","name":"ship-it","backend":"test"}`))
	testutil.Equal(t, w.Code, http.StatusCreated)
	var resp struct {
		OrchestratorID int64  `json:"orchestrator_id"`
		RoleID         int64  `json:"role_id"`
		TaskID         string `json:"task_id"`
		Name           string `json:"name"`
	}
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	testutil.True(t, resp.Name != "ship-it" && strings.HasPrefix(resp.Name, "ship-it"))

	task, err := d.Get(resp.TaskID)
	testutil.NoError(t, err)
	testutil.Equal(t, task.Status, model.StatusInProgress)
	// The orientation names the de-collided orchestrator, then carries the goal.
	testutil.Equal(t, task.Prompt, agent.HeraCoordinatorOrientation(resp.Name)+"\n\n---\n\nShip the thing")

	var found bool
	for _, o := range getHera(t, srv).Orchestrators {
		for _, r := range o.Roles {
			if r.RoleID == resp.RoleID {
				found = r.Kind == "coordinator" && r.Name == "coord" && r.TaskID == resp.TaskID
			}
		}
	}
	testutil.True(t, found)
}

func TestHandleHeraCreateOrch_DerivesName(t *testing.T) {
	srv, _ := createOrchFixture(t)
	w := postOrch(srv, masterReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"Rewrite the billing exporter","backend":"test"}`))
	testutil.Equal(t, w.Code, http.StatusCreated)
	testutil.Contains(t, w.Body.String(), agent.DeriveHeraWorkerName("Rewrite the billing exporter"))
	testutil.Contains(t, w.Body.String(), `"start_pending":false`)
}

func TestHandleHeraCreateOrch_Rejects(t *testing.T) {
	srv, d := createOrchFixture(t)
	cases := []struct {
		name string
		req  *http.Request
		want int
	}{
		{"no scope", authedReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"x"}`), http.StatusForbidden},
		{"bad json", masterReq("POST", "/api/hera/orchestrators", `{`), http.StatusBadRequest},
		{"no prompt", masterReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"  "}`), http.StatusBadRequest},
		{"no project", masterReq("POST", "/api/hera/orchestrators", `{"prompt":"x"}`), http.StatusBadRequest},
		{"unknown project", masterReq("POST", "/api/hera/orchestrators", `{"project":"nope","prompt":"x"}`), http.StatusBadRequest},
		{"unknown backend", masterReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"x","backend":"nope"}`), http.StatusBadRequest},
		{"disallowed model", masterReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"x","model":"nope"}`), http.StatusUnprocessableEntity},
		{"unknown account", masterReq("POST", "/api/hera/orchestrators", `{"project":"proj","prompt":"x","account":"nope"}`), http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, postOrch(srv, tc.req).Code, tc.want)
		})
	}
	orchs, err := d.ListHeraOrchestrators(true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(orchs), 0)
}

func TestHandleHera_ProjectTreeFields(t *testing.T) {
	srv, d := testServer(t)
	orch, err := d.CreateHeraOrchestrator("top", "")
	testutil.NoError(t, err)
	task := &model.Task{Name: "w", Project: "p", Status: model.StatusInProgress}
	testutil.NoError(t, d.Add(task))
	worker, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "built", Kind: db.HeraKindWorker, ArgusProject: "p",
	}, task.ID, "/tmp/wt")
	testutil.NoError(t, err)
	testutil.NoError(t, d.PinHeraRole(worker.ID))
	testutil.NoError(t, d.SetMeta(task.ID, "pr", "state", "approved"))
	_, err = d.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "later", Kind: db.HeraKindWorker, ArgusProject: "p"})
	testutil.NoError(t, err)

	oj := getHera(t, srv).Orchestrators[0]
	testutil.Equal(t, oj.AgentCount, 2)
	roles := map[string]heraRoleJSON{}
	for _, r := range oj.Roles {
		roles[r.Name] = r
	}
	testutil.True(t, roles["built"].Pinned)
	testutil.Equal(t, roles["built"].PRState, "approved")
	testutil.Equal(t, roles["built"].ArgusProject, "p")
	testutil.True(t, roles["later"].Planned)
	testutil.True(t, !roles["later"].Pinned)
}

func TestBoardLevelName(t *testing.T) {
	for want, level := range map[string]heramodel.BoardLevel{
		"": heramodel.BoardLevelNone, "info": heramodel.BoardLevelInfo,
		"warn": heramodel.BoardLevelWarn, "critical": heramodel.BoardLevelCritical,
	} {
		testutil.Equal(t, boardLevelName(level), want)
	}
}
