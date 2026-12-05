package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecisionRequestValidation(t *testing.T) {
	s, d, c, _, i := boardRESTFixture(t)
	device, _, err := MintToken(d, "phone")
	testutil.NoError(t, err)
	plugin, _, err := MintTokenWithScope(d, "plugin", "sample")
	testutil.NoError(t, err)
	worker, err := d.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: c.OrchestratorID, Name: "worker", Kind: db.HeraKindWorker})
	testutil.NoError(t, err)
	handler := s.httpHandler()
	base := fmt.Sprintf("/api/hera/roles/%d/board", c.ID)
	for _, tc := range []struct {
		name, method, path, body, token string
		status                          int
	}{
		{"device reads", "GET", base + "/decisions", "", device, 200},
		{"master reads", "GET", base + "/decisions", "", "test-token", 200},
		{"plugin cannot read", "GET", base + "/decisions", "", plugin, 403},
		{"plugin cannot mint", "POST", base + "/decision-link", "{}", plugin, 403},
		{"device mints optional body", "POST", base + "/decision-link", "", device, 200},
		{"focus", "POST", base + "/decision-link", fmt.Sprintf(`{"focus_item_id":%d}`, i.ID), device, 200},
		{"invalid focus", "POST", base + "/decision-link", `{"focus_item_id":99999}`, device, 400},
		{"invalid role id", "GET", "/api/hera/roles/no/board/decisions", "", device, 400},
		{"missing role", "POST", "/api/hera/roles/99999/board/decision-link", "{}", device, 404},
		{"worker", "POST", fmt.Sprintf("/api/hera/roles/%d/board/decision-link", worker.ID), "{}", device, 400},
		{"trailing mint json", "POST", base + "/decision-link", `{} {}`, device, 400},
		{"zero revision", "POST", base + "/answers", fmt.Sprintf(`{"answers":[{"item_id":%d,"expected_updated_at":"0001-01-01T00:00:00Z","choice":"other","note":"answer"}]}`, i.ID), device, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer "+tc.token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			testutil.Equal(t, w.Code, tc.status)
		})
	}
	testutil.NoError(t, s.board.ResolveHeraBoardItem(c.ID, i.ID, "agent", ""))
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", base+"/decision-link", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer "+device)
	handler.ServeHTTP(w, r)
	testutil.Equal(t, w.Code, 200)
}

func TestDecisionMixedAnswers(t *testing.T) {
	s, d, c, _, one := boardRESTFixture(t)
	two, err := s.board.PostHeraBoardItem(c.ID, "decision", "Two", "Old")
	testutil.NoError(t, err)
	three, err := s.board.PostHeraBoardItem(c.ID, "decision", "Three", "Body")
	testutil.NoError(t, err)
	_, err = s.board.UpdateHeraBoardItem(c.ID, two.ID, "decision", "Two", "Changed")
	testutil.NoError(t, err)
	testutil.NoError(t, s.board.ResolveHeraBoardItem(c.ID, three.ID, "agent", ""))
	body, err := json.Marshal(map[string]any{"answers": []db.HeraBoardAnswer{{ItemID: one.ID, ExpectedUpdatedAt: one.UpdatedAt, Choice: "other", Note: "Answer"}, {ItemID: two.ID, ExpectedUpdatedAt: two.UpdatedAt, Choice: "other", Note: "Draft"}, {ItemID: three.ID, ExpectedUpdatedAt: three.UpdatedAt, Choice: "other", Note: "Too late"}}})
	testutil.NoError(t, err)
	handler := s.httpHandler()
	call := func() *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", fmt.Sprintf("/api/hera/roles/%d/board/answers", c.ID), strings.NewReader(string(body)))
		r.Header.Set("Authorization", "Bearer test-token")
		handler.ServeHTTP(w, r)
		return w
	}
	w := call()
	testutil.Equal(t, w.Code, 200)
	var result struct{ Results []db.HeraBoardAnswerResult }
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	testutil.Equal(t, result.Results[0].Outcome, "resolved")
	testutil.Equal(t, result.Results[1].Outcome, "conflict")
	testutil.Equal(t, result.Results[1].Item.Body, "Changed")
	testutil.Equal(t, result.Results[2].Outcome, "already_resolved")
	boardtest.Drain(t, s.board)
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 1)
	testutil.Equal(t, call().Code, 200)
	boardtest.Drain(t, s.board)
	testutil.Equal(t, len(mustMsgs(t, d, c.ID)), 1)
}

func TestDecisionStructuredJSON(t *testing.T) {
	s, _, c, _, item := boardRESTFixture(t)
	structure := &db.HeraBoardStructure{Options: []db.HeraBoardOption{{ID: "retry", Label: "Retry"}, {ID: "wait", Label: "Wait"}}, Recommended: "retry", Reason: "Recover"}
	item, err := s.board.UpdateHeraBoardItem(c.ID, item.ID, item.Kind, item.Subject, item.Body, structure)
	testutil.NoError(t, err)
	_, err = s.board.PostHeraBoardItem(c.ID, "fyi", "Only a notice", "Body")
	testutil.NoError(t, err)
	handler := s.httpHandler()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", fmt.Sprintf("/api/hera/roles/%d/board/decisions", c.ID), nil)
	r.Header.Set("Authorization", "Bearer test-token")
	handler.ServeHTTP(w, r)
	testutil.Equal(t, w.Code, 200)
	var response struct {
		RoleID      int64               `json:"role_id"`
		Coordinator string              `json:"coordinator"`
		Items       []*db.HeraBoardItem `json:"items"`
	}
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	testutil.Equal(t, response.RoleID, c.ID)
	testutil.Equal(t, response.Coordinator, c.Name)
	testutil.Equal(t, len(response.Items), 1)
	testutil.DeepEqual(t, response.Items[0].Structured, structure)
	testutil.Equal(t, response.Items[0].ResolutionChoice, "")
	testutil.Equal(t, response.Items[0].UpdatedAt, item.UpdatedAt)
	count, _, err := s.board.HeraBoardUnread(c.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, count, 2)
	testutil.Equal(t, response.Items[0].Read, false)
}
