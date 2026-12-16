package model

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

// seedLinkedSubTeam builds a parent team with a bridge worker and a child team
// explicitly linked under that worker. It returns the bridge worker and the
// child coordinator.
func seedLinkedSubTeam(t *testing.T, d *db.DB) (bridge, childCoord *db.HeraRole) {
	t.Helper()
	parent := seedOrch(t, d, "parent")
	seedBoundRole(t, d, parent, "coord", db.HeraKindCoordinator, "t-parent")
	bridge = seedBoundRole(t, d, parent, "sub", db.HeraKindWorker, "t-sub")
	child := seedOrch(t, d, "child")
	childCoord = seedBoundRole(t, d, child, "coord", db.HeraKindCoordinator, "t-child")
	testutil.NoError(t, d.CreateHeraOrchLink(parent, child, bridge.ID))
	return bridge, childCoord
}

func boardRow(rows []BoardCoordinator, role int64) *BoardCoordinator {
	for i := range rows {
		if rows[i].RoleID == role {
			return &rows[i]
		}
	}
	return nil
}

func TestBoardNavigationExplicitLinkBridge(t *testing.T) {
	t.Run("live bridge nests the child", func(t *testing.T) {
		d := memDB(t)
		_, child := seedLinkedSubTeam(t, d)
		m, err := BuildModel(d, nil, nil, nil, nil)
		testutil.NoError(t, err)
		row := boardRow(m.BoardNavigation(), child.ID)
		if row == nil {
			t.Fatal("child board missing from navigation")
		}
		testutil.Equal(t, row.ParentRoleID != nil, true)
		_, ok := m.ExplicitLinks[child.OrchestratorID]
		testutil.Equal(t, ok, true)
	})

	t.Run("nuked bridge leaves the child as a top-level board", func(t *testing.T) {
		d := memDB(t)
		bridge, child := seedLinkedSubTeam(t, d)
		testutil.NoError(t, d.NukeHeraRole(bridge.ID))
		m, err := BuildModel(d, nil, nil, nil, nil)
		testutil.NoError(t, err)
		_, ok := m.ExplicitLinks[child.OrchestratorID]
		testutil.Equal(t, ok, false)
		row := boardRow(m.BoardNavigation(), child.ID)
		if row == nil {
			t.Fatal("child board missing from navigation")
		}
		testutil.Nil(t, row.ParentRoleID)
	})

	t.Run("archived bridge still denies the branch", func(t *testing.T) {
		d := memDB(t)
		bridge, child := seedLinkedSubTeam(t, d)
		testutil.NoError(t, d.ArchiveHeraRole(bridge.ID))
		m, err := BuildModel(d, nil, nil, nil, nil)
		testutil.NoError(t, err)
		_, ok := m.ExplicitLinks[child.OrchestratorID]
		testutil.Equal(t, ok, true)
		testutil.Nil(t, boardRow(m.BoardNavigation(), child.ID))
	})
}
