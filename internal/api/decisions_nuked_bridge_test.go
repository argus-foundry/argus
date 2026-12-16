package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

// A sub-team linked under a worker that was later nuked is a top-level team
// on the rail, so its board must stay openable (fix-nuked-bridge-board-visibility).
func TestTakkDecisionLinkAfterBridgeWorkerNuked(t *testing.T) {
	s, database := testServer(t)
	store, upstream := boardtest.Takk(t, database)
	s.SetBoardStore(store)
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))

	parent, err := database.CreateHeraOrchestrator("Parent", "")
	testutil.NoError(t, err)
	_, err = database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: parent.ID, Name: "coord", Kind: db.HeraKindCoordinator})
	testutil.NoError(t, err)
	bridge, err := database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: parent.ID, Name: "sub", Kind: db.HeraKindWorker})
	testutil.NoError(t, err)
	child, err := database.CreateHeraOrchestrator("Child", "")
	testutil.NoError(t, err)
	childCoord, err := database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: child.ID, Name: "coord", Kind: db.HeraKindCoordinator})
	testutil.NoError(t, err)
	testutil.NoError(t, database.CreateHeraOrchLink(parent.ID, child.ID, bridge.ID))
	item, err := store.PostHeraBoardItem(childCoord.ID, "fyi", "Heads up", "Context")
	testutil.NoError(t, err)

	handler := s.httpHandler()
	link := func() *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		path := fmt.Sprintf("/api/hera/roles/%d/board/decision-link", childCoord.ID)
		handler.ServeHTTP(w, authedReq("POST", path, fmt.Sprintf(`{"focus_item_id":%d}`, item.ID)))
		return w
	}
	testutil.Equal(t, link().Code, http.StatusOK)

	testutil.NoError(t, database.NukeHeraRole(bridge.ID))
	w := link()
	testutil.Equal(t, w.Code, http.StatusOK)
	testutil.Contains(t, w.Body.String(), "/decide#ticket=")
}
