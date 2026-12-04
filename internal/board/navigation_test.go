package board

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestNavigationSync(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	rootID := coordinator(t, database, "root")
	childID := coordinator(t, database, "child")
	hiddenID := coordinator(t, database, "hidden")
	conn, _ := embeddedClient(t)
	s, err := NewTakkStore(t.Context(), database, conn)
	testutil.NoError(t, err)
	hidden, err := s.roleBoard(t.Context(), hiddenID, true)
	testutil.NoError(t, err)
	root, err := database.HeraRole(rootID)
	testutil.NoError(t, err)
	child, err := database.HeraRole(childID)
	testutil.NoError(t, err)
	m := heramodel.Model{
		Active: []heramodel.OrchView{
			{ID: root.OrchestratorID, Name: "Root", Roles: []heramodel.RoleView{{RoleID: rootID, OrchID: root.OrchestratorID, Kind: db.HeraKindCoordinator}}},
			{ID: child.OrchestratorID, Name: "Nested", Roles: []heramodel.RoleView{{RoleID: childID, OrchID: child.OrchestratorID, Kind: db.HeraKindCoordinator}}},
		},
		ExplicitLinks: map[int64]db.HeraOrchLink{
			child.OrchestratorID: {ParentOrchestratorID: root.OrchestratorID, ParentRoleID: rootID},
		},
	}
	rows := m.BoardNavigation()
	testutil.Equal(t, len(rows), 2)
	testutil.NoError(t, s.SyncNavigation(t.Context(), rows))
	testutil.NoError(t, s.SyncNavigation(t.Context(), rows))
	rootBoard, err := s.roleBoard(t.Context(), rootID, false)
	testutil.NoError(t, err)
	childBoard, err := s.roleBoard(t.Context(), childID, false)
	testutil.NoError(t, err)
	hidden, err = conn.GetBoard(t.Context(), hidden.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, childBoard.ParentBoardID, rootBoard.ID)
	testutil.Equal(t, childBoard.Title, "Nested")
	testutil.Equal(t, childBoard.SortOrder, 1)
	testutil.Equal(t, hidden.Hidden, true)
	testutil.Equal(t, rootBoard.ExternalKey, roleKey(rootID, false))
	testutil.Equal(t, rootBoard.Hidden, false)

	// Reconstruct from external keys after a restart, including the hidden row.
	restarted, err := NewTakkStore(t.Context(), database, conn)
	testutil.NoError(t, err)
	fromCache, err := restarted.roleBoard(t.Context(), childID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, fromCache, childBoard)
}
