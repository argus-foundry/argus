package board

import (
	"encoding/json"
	"fmt"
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
