package apiclient

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLaunchRoutingClientSeparatesPreviewAndObservation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.Method, http.MethodGet)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/launch-routing":
			testutil.Equal(t, r.URL.Query().Get("project"), "test & project")
			testutil.Equal(t, r.URL.Query().Get("backend"), "pi")
			testutil.Equal(t, r.URL.Query().Get("account"), "default")
			_, _ = fmt.Fprint(w, `{"state":"preview","message":"Sonnet"}`)
		case "/api/launch-routing/policies":
			_, _ = fmt.Fprint(w, `{"policies":[{"backend":"pi","message":"Sonnet","windows":["claude weekly 20%"]}]}`)
		case "/api/tasks/task one/launch-route":
			_, _ = fmt.Fprint(w, `{"state":"applied","message":"Sonnet","observed_model":"openai-codex/gpt-6.2-sol"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "token")
	preview, err := c.LaunchPreview(t.Context(), &model.Task{Project: "test & project", Backend: "pi", Account: "default"})
	testutil.NoError(t, err)
	testutil.Equal(t, preview.State, "preview")
	testutil.Equal(t, preview.ObservedModel, "")
	rows, err := c.LaunchPolicyStatuses(t.Context())
	testutil.NoError(t, err)
	testutil.Equal(t, len(rows), 1)
	testutil.DeepEqual(t, rows[0].Windows, []string{"claude weekly 20%"})
	actual, err := c.TaskLaunchRoute(t.Context(), "task one")
	testutil.NoError(t, err)
	testutil.Equal(t, actual.Message, "Sonnet")
	testutil.Equal(t, actual.ObservedModel, "openai-codex/gpt-6.2-sol")
}
