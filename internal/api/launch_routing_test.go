package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

const testLaunchPolicy = `
[[backend_routing.tier]]
backend = "pi"
probe = "none"

[[launch_routing.policy]]
backend = "pi"
[[launch_routing.policy.target]]
model = "openai-codex/gpt-6.2-sol"
oauth_account = "default"
weekly_below = 100
allow_unknown_usage = true
`

func TestLaunchRoutingREST(t *testing.T) {
	srv, d := accountsServer(t, testLaunchPolicy)
	probeCalls := 0
	defer backendtier.SetFreshener(func() { probeCalls++ })()
	clock := time.Now().Add(-time.Second)
	target := launchrouting.Target{Backend: "pi", Model: "openai-codex/gpt-6.2-sol", Quota: launchrouting.QuotaKey{Domain: "codex", Account: "default"}}
	testutil.NoError(t, d.PutLaunchAuth("pi", launchrouting.AuthSnapshot{CheckedAt: clock, Ready: []launchrouting.Target{target}}))
	task := &model.Task{Name: "launcher task", Backend: "pi"}
	testutil.NoError(t, d.Add(task))
	h := authMiddleware("test-token", d, nil, srv.routes())
	get := func(path string, dst any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedReq(http.MethodGet, path, ""))
		testutil.Equal(t, w.Code, http.StatusOK)
		testutil.Equal(t, w.Header().Get("Cache-Control"), "no-store")
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), dst))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/launch-routing?backend=pi", nil))
	testutil.Equal(t, w.Code, http.StatusUnauthorized)
	var preview launchrouting.Projection
	get("/api/launch-routing?backend=pi", &preview)
	testutil.Equal(t, preview.State, "preview")
	testutil.Equal(t, preview.Decision.Target, target)
	testutil.Contains(t, preview.Message, "weekly missing")
	auth, err := d.LaunchAuth("pi")
	testutil.NoError(t, err)
	testutil.Equal(t, auth.CheckedAt.Equal(clock), true)
	var settings struct{ Policies []launchrouting.PolicyStatus }
	get("/api/launch-routing/policies", &settings)
	testutil.Equal(t, len(settings.Policies), 1)
	testutil.Equal(t, probeCalls, 0)
	var applied launchrouting.Projection
	path := "/api/tasks/" + task.ID + "/launch-route"
	get(path, &applied)
	testutil.Equal(t, applied.State, "")
	testutil.NoError(t, d.PutLaunchDecision(task.ID, launchrouting.Projection{Decision: preview.Decision, State: "applied", At: clock}))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedReq(http.MethodPut, "/api/tasks/"+task.ID+"/meta", `{"namespace":"argus.launch_routing","key":"last_launch","value":"forged"}`))
	testutil.Equal(t, w.Code, http.StatusForbidden)
	get(path, &applied)
	testutil.Equal(t, applied.State, "applied")
	testutil.Equal(t, applied.Decision.Target, target)
	testutil.Equal(t, applied.ObservedModel, "") // not a fabricated runtime observation
}
