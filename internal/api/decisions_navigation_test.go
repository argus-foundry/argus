package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecideTaskBoards(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		s, d, _, _, _ := boardRESTFixture(t, backend)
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
		handler := s.decisionMiddleware(authMiddleware("test-token", d, nil, s.routes(), "/api/hera/board/decision-session"))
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
	})
}

func TestRailBoardSessionAndPhoneLaunch(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		s, d, c, _, _ := boardRESTFixture(t, backend)
		o, err := d.CreateHeraOrchestrator("other", "")
		testutil.NoError(t, err)
		other, err := d.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: o.ID, Name: "coord", Kind: db.HeraKindCoordinator})
		testutil.NoError(t, err)
		_, err = s.board.PostHeraBoardItem(other.ID, "fyi", "Notice", "Body")
		testutil.NoError(t, err)
		handler := s.decisionMiddleware(authMiddleware("test-token", d, nil, s.routes(), "/api/hera/board/decision-session"))
		call := func(method, path, body, token string) *httptest.ResponseRecorder {
			t.Helper()
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("X-Argus-Auth", "master")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w
		}
		w := call("POST", "/api/hera/board/decision-link", "{}", "test-token")
		testutil.Equal(t, w.Code, 200)
		var link struct{ Ticket, Path string }
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &link))
		testutil.Equal(t, link.Path, "/decide")
		w = call("POST", "/api/hera/board/decision-session", fmt.Sprintf(`{"ticket":%q}`, link.Ticket), "")
		testutil.Equal(t, w.Code, 200)
		var session struct {
			Session       string
			InitialRoleID int64 `json:"initial_role_id"`
		}
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &session))
		testutil.Equal(t, session.InitialRoleID > 0, true)
		for _, role := range []int64{c.ID, other.ID} {
			testutil.Equal(t, call("GET", fmt.Sprintf("/api/hera/roles/%d/board/decide-items", role), "", session.Session).Code, 200)
		}
		testutil.Equal(t, call("GET", "/api/hera/board/decision-navigation", "", session.Session).Code, 200)
		for _, path := range []string{"/api/hera", "/api/hera/board/decision-counts", fmt.Sprintf("/api/hera/roles/%d/board/fyi-actions/test", c.ID)} {
			testutil.Equal(t, call("GET", path, "", session.Session).Code, 403)
		}
		testutil.NoError(t, d.ArchiveHeraRole(other.ID))
		w = call("GET", fmt.Sprintf("/api/hera/roles/%d/board/decide-items", other.ID), "", session.Session)
		testutil.Equal(t, w.Code, 403)
		testutil.Contains(t, w.Body.String(), "board_not_visible")
		testutil.Equal(t, call("GET", fmt.Sprintf("/api/hera/roles/%d/board/decide-items", c.ID), "", session.Session).Code, 200)
		testutil.Equal(t, call("POST", "/api/hera/board/decision-link", "{} {}", "test-token").Code, 400)
	})
}
