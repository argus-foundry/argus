package board

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHeraBoardRailLevel(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	role := coordinator(t, database, "lvl")
	testutil.Equal(t, store.HeraBoardRailLevel(role), heramodel.BoardLevelNone)

	for _, tc := range []struct {
		kind string
		want heramodel.BoardLevel
	}{
		{"fyi", heramodel.BoardLevelInfo},
		{"decision", heramodel.BoardLevelWarn},
	} {
		_, err = store.PostHeraBoardItem(role, tc.kind, "Subject "+tc.kind, "")
		testutil.NoError(t, err)
		testutil.NoError(t, store.DrainNotices(t.Context()))
		testutil.Equal(t, store.HeraBoardRailLevel(role), tc.want)
	}
}
