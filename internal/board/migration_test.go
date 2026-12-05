package board

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestPrepareLegacyBoardsIncludesArchivedOwners(t *testing.T) {
	s, _ := takkFixture(t)
	parent, child, archived := coordinator(t, s.database, "parent"), coordinator(t, s.database, "child"), coordinator(t, s.database, "archived")
	nav := []heramodel.BoardCoordinator{
		{RoleID: parent, Orchestrator: "Parent"},
		{RoleID: child, ParentRoleID: &parent, Orchestrator: "Child"},
	}
	owners := []db.LegacyBoardOwner{
		{RoleID: parent, Title: "Parent"},
		{RoleID: child, Title: "Child"},
		{RoleID: archived, Title: "Archived standalone task", Solo: true},
	}
	mapping, err := s.PrepareLegacyBoards(t.Context(), owners, nav)
	testutil.NoError(t, err)
	testutil.Equal(t, mapping[child].ParentBoardID, mapping[parent].ID)
	testutil.Equal(t, mapping[child].SortOrder, 1)
	testutil.Equal(t, mapping[archived].ExternalKey, fmt.Sprintf("argus:task:%d", archived))
	testutil.Equal(t, mapping[archived].Hidden, true)
	testutil.Equal(t, mapping[archived].Title, owners[2].Title)
	hidden, err := s.client.GetBoard(t.Context(), mapping[archived].ID)
	testutil.NoError(t, err)
	testutil.Equal(t, hidden, mapping[archived])
	_, err = s.PrepareLegacyBoards(t.Context(), owners, nav[1:])
	testutil.Contains(t, err.Error(), "no preceding parent")
}

func TestHistoricalTaskFieldsPreserveOriginalStorage(t *testing.T) {
	updated := time.Now().UTC()
	data := json.RawMessage(`{"state":"in_progress","pr_url":"https://github.com/argus-foundry/argus/pull/1"}`)
	evidence := json.RawMessage(`{"pr_head_sha":"abcdef"}`)
	fields, err := HistoricalTaskFields(data, evidence, updated, true)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, fields["task_data"], data)
	testutil.DeepEqual(t, fields["task_observation"], evidence)
	testutil.Equal(t, string(fields["state"]), `"in_progress"`)
	_, err = HistoricalTaskFields(nil, evidence, updated, true)
	testutil.Contains(t, err.Error(), "decode board task")
}

func TestPrepareLegacyBoardsRetriesFailedProvisioning(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, want string
		visible                  bool
	}{
		{"visible settings read", http.MethodGet, "/api/v1/boards/1/settings", "get board kinds", true},
		{"hidden membership", http.MethodPut, "/api/v1/boards/1/members/argus-human", "grant human board membership", false},
		{"hidden settings write", http.MethodPatch, "/api/v1/boards/1/settings", "enable Task kind", false},
		{"hidden metadata", http.MethodPatch, "/api/v1/boards/1", "sync board navigation", false},
		{"visible metadata", http.MethodPatch, "/api/v1/boards/1", "sync board navigation", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fail atomic.Bool
			s, role := takkFixture(t, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if fail.Load() && r.Method == tc.method && r.URL.Path == tc.path {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			var nav []heramodel.BoardCoordinator
			if tc.visible {
				nav = []heramodel.BoardCoordinator{{RoleID: role, Orchestrator: "Team"}}
			}
			owners := []db.LegacyBoardOwner{{RoleID: role, Title: "Team"}}
			fail.Store(true)
			_, err := s.PrepareLegacyBoards(t.Context(), owners, nav)
			testutil.ErrorIs(t, err, ErrBoardUnavailable)
			testutil.Contains(t, err.Error(), tc.want)
			fail.Store(false)
			boards, err := s.PrepareLegacyBoards(t.Context(), owners, nav)
			testutil.NoError(t, err)
			testutil.Equal(t, boards[role].ID, int64(1))
			testutil.Equal(t, boards[role].Hidden, !tc.visible)
			testutil.Equal(t, boards[role].Title, "Team")
		})
	}
}
