package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardDisabledRoutes(t *testing.T) {
	s, database := testServer(t)
	s.SetBoardStore(board.Disabled(database))
	s.SetBoardDisabled(true)
	handler := s.takkDecideMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	for _, tc := range []struct {
		method, path string
		page         bool
	}{
		{"GET", "/decide", true},
		{"GET", "/decide/", true},
		{"GET", "/settings", true},
		{"GET", "/settings/settings.js", false},
		{"GET", "/api/v1/settings", false},
		{"PATCH", "/api/v1/settings", false},
		{"GET", "/api/v1/boards", false},
		{"POST", "/api/hera/board/decision-link", false},
		{"GET", "/api/hera/board/decision-counts", false},
		{"GET", "/api/hera/roles/3/board", false},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
			if tc.page {
				testutil.Contains(t, w.Header().Get("Content-Type"), "text/html")
				testutil.Contains(t, w.Body.String(), "[board] enabled = false")
				return
			}
			var body map[string]string
			testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			testutil.Equal(t, body["code"], "board_disabled")
			testutil.Contains(t, body["error"], "[board] enabled = false")
		})
	}
	// Unrelated routes are untouched.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/tasks", nil))
	testutil.Equal(t, w.Code, http.StatusTeapot)
}

func TestBoardDisabledMutationAndSettings(t *testing.T) {
	s, database := testServer(t)
	s.SetBoardStore(board.Disabled(database))
	s.SetBoardDisabled(true)
	w := httptest.NewRecorder()
	s.writeBoardResult(w, "read", 1, 1, nil, 0, board.ErrBoardDisabled)
	testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
	testutil.Contains(t, w.Body.String(), `"code":"board_disabled"`)

	w = httptest.NewRecorder()
	s.routes().ServeHTTP(w, authedReq("GET", "/api/settings", ""))
	var got struct {
		Board struct{ Enabled bool } `json:"board"`
	}
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	testutil.Equal(t, got.Board.Enabled, false)

	s.SetBoardDisabled(false)
	w = httptest.NewRecorder()
	s.routes().ServeHTTP(w, authedReq("GET", "/api/settings", ""))
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	testutil.True(t, got.Board.Enabled)
}
