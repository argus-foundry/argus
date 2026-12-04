package boardtest

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardFixturesDeliverOneNoticeOnEachStore(t *testing.T) {
	Each(t, func(t *testing.T, backend string) {
		database, err := db.OpenInMemory()
		testutil.NoError(t, err)
		t.Cleanup(func() { testutil.NoError(t, database.Close()) })
		store := Open(t, database, backend)
		orch, err := database.CreateHeraOrchestrator("fixture", "")
		testutil.NoError(t, err)
		role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
			OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
		})
		testutil.NoError(t, err)
		item, err := store.PostHeraBoardItem(role.ID, "decision", "Proceed?", "")
		testutil.NoError(t, err)
		_, _, err = store.DismissHeraBoardItem(role.ID, item.ID, item.UpdatedAt, "No")
		testutil.NoError(t, err)
		Drain(t, store)
		Drain(t, store)
		messages, err := database.HeraInbox(role.ID)
		testutil.NoError(t, err)
		testutil.Equal(t, len(messages), 1)
		testutil.Contains(t, messages[0].Body, "No")
	})
}
