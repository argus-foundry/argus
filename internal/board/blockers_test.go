package board

import (
	"encoding/json"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestHeraBoardRailBlockers(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	role := coordinator(t, database, "blk")
	testutil.Equal(t, store.HeraBoardRailBlockers(role), 0)

	blocking := true
	item, err := store.PostHeraBoardItemWithMetadata(role, "action", "Stuck", "", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	testutil.NoError(t, store.DrainNotices(t.Context()))
	testutil.Equal(t, store.HeraBoardRailBlockers(role), 1)

	testutil.NoError(t, store.ReadHeraBoardItem(role, item.ID))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	unread, _, err := store.HeraBoardRailUnread(role)
	testutil.NoError(t, err)
	testutil.Equal(t, unread, 0)
	testutil.Equal(t, store.HeraBoardRailBlockers(role), 1)

	items, err := store.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.Equal(t, items[0].Blocker, true)

	deferred, _, err := store.SetHeraBoardItemDeferred(role, item.ID, true, items[0].UpdatedAt)
	testutil.NoError(t, err)
	testutil.Equal(t, deferred.Blocker, false)
	testutil.Equal(t, store.HeraBoardRailBlockers(role), 0)
	restored, _, err := store.SetHeraBoardItemDeferred(role, item.ID, false, deferred.UpdatedAt)
	testutil.NoError(t, err)
	testutil.Equal(t, restored.Blocker, true)

	testutil.NoError(t, store.ResolveHeraBoardWorkItem(role, item.ID, "done", ""))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	testutil.Equal(t, store.HeraBoardRailBlockers(role), 0)
}

func TestHeraBoardBlockersSkipQuietCustomKinds(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	role := coordinator(t, database, "custom")
	_, err = store.PostHeraBoardItem(role, "fyi", "Make the board", "")
	testutil.NoError(t, err)
	wire, err := conn.ListBoards(t.Context(), client.BoardListQuery{})
	testutil.NoError(t, err)
	board := wire.Boards[0].ID

	for _, quiet := range []bool{false, true} {
		key := "ops/loud"
		if quiet {
			key = "ops/quiet"
		}
		_, err = conn.PublishKind(t.Context(), client.Kind{
			Key: key, Version: 1, Label: key, Purpose: "test", Initial: "open", Quiet: quiet,
			States: []client.State{{Key: "open"}, {Key: "done", Terminal: true}},
			Fields: []client.Field{{Key: "blocking", Type: client.FieldBoolean}},
		})
		testutil.NoError(t, err)
		settings, err := conn.GetBoardSettings(t.Context(), board)
		testutil.NoError(t, err)
		settings.Kinds = append(settings.Kinds, key)
		_, err = conn.SetBoardSettings(t.Context(), board, settings)
		testutil.NoError(t, err)
		_, err = conn.PostItem(t.Context(), board, client.PostInput{
			Kind: key, Subject: key, Fields: map[string]json.RawMessage{"blocking": json.RawMessage("true")},
		})
		testutil.NoError(t, err)
	}
	testutil.NoError(t, store.DrainNotices(t.Context()))
	testutil.Equal(t, store.HeraBoardRailBlockers(role), 1)
}
