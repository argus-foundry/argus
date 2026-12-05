package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecideTaskBoards(t *testing.T) {
	s, d, _, _, _ := boardRESTFixture(t)
	task := &model.Task{ID: "solo", Name: "Solo rollout"}
	testutil.NoError(t, d.Add(task))
	item, err := s.board.PostHeraTaskBoardItem(task.ID, "decision", "Choose", "Context", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	postTask := func(subject string) *db.HeraBoardItem {
		t.Helper()
		work, err := s.board.PostHeraTaskBoardItem(task.ID, db.HeraBoardKindTask, subject, "Context", db.HeraBoardMetadataPatch{
			Task: &db.HeraBoardTaskPatch{State: new(db.HeraBoardTaskPending)},
		})
		testutil.NoError(t, err)
		return work
	}
	work, past := postTask("Open solo work"), postTask("Finished solo work")
	testutil.NoError(t, s.board.ResolveHeraBoardWorkItem(item.RoleID, past.ID, "done", "Finished"))
	rows, err := s.decisionNavigation()
	testutil.NoError(t, err)
	testutil.Equal(t, rows[len(rows)-1].RoleID, item.RoleID)
	testutil.Equal(t, rows[len(rows)-1].TaskName, task.Name)
	testutil.Equal(t, rows[len(rows)-1].Decisions, 1)
	testutil.Equal(t, rows[len(rows)-1].Tasks, 1)
	handler := s.httpHandler()
	for _, tc := range []struct {
		name, query string
		ids         []int64
	}{
		{"open", "", []int64{item.ID, work.ID}},
		{"finished", "?include_finished_tasks=true", []int64{item.ID, work.ID, past.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", fmt.Sprintf("/api/hera/roles/%d/board/decide-items%s", item.RoleID, tc.query), nil)
			r.Header.Set("Authorization", "Bearer test-token")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			testutil.Equal(t, w.Code, 200)
			var result struct {
				OwnerKind string `json:"owner_kind"`
				Tasks     int
				Items     []*db.HeraBoardItem
			}
			testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
			testutil.Equal(t, result.OwnerKind, "task")
			testutil.Equal(t, result.Tasks, 1)
			var ids []int64
			for _, i := range result.Items {
				ids = append(ids, i.ID)
			}
			testutil.DeepEqual(t, ids, tc.ids)
		})
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/api/hera/roles/%d/archive", item.RoleID), nil)
	s.routes().ServeHTTP(rr, req)
	testutil.Equal(t, rr.Code, 404)
	testutil.NoError(t, d.SetArchived(task.ID, true))
	visible, err := s.decisionVisible(item.RoleID)
	testutil.NoError(t, err)
	testutil.False(t, visible)
}
