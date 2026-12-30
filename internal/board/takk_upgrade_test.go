package board

import (
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

// testdata/takk-1.16.0-todos.sql is the dump of a board written through Argus
// on Takk v1.16.0 (schema 18), with its token row removed: one todo each open,
// deferred, commented, started, done and dropped, for coordinator role 1.
func TestTakk116TodosUpgrade(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	dump, err := os.ReadFile("testdata/takk-1.16.0-todos.sql")
	testutil.NoError(t, err)
	old, err := sql.Open("sqlite", filepath.Join(dir, "board.sqlite"))
	testutil.NoError(t, err)
	_, err = old.Exec(string(dump))
	testutil.NoError(t, err)
	testutil.NoError(t, old.Close())

	server, err := embed.New(t.Context(), embed.Options{DataDir: dir})
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, server.Close()) })
	auth, err := server.Bootstrap(t.Context(), embed.BootstrapOptions{AdministratorID: administrator, HumanID: humanPrincipal, HumanName: "Aaron"})
	testutil.NoError(t, err)
	listener := httptest.NewServer(server)
	t.Cleanup(listener.Close)
	conn, err := client.New(listener.URL, auth.AdministratorToken, listener.Client())
	testutil.NoError(t, err)
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	s, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	role := coordinator(t, database, "team")
	testutil.Equal(t, role, int64(1))

	items, err := s.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	byName := map[string]*db.HeraBoardItem{}
	for _, i := range items {
		byName[i.Subject] = i
		testutil.Equal(t, i.Body, "body of "+i.Subject)
		testutil.Nil(t, i.SentBack)
	}
	testutil.Equal(t, len(byName), 6)
	testutil.Equal(t, byName["deferred"].DeferredAt != nil, true)
	testutil.Equal(t, byName["started"].StartedAt != nil, true)
	testutil.Equal(t, byName["done"].ResolutionChoice, "done")
	testutil.Equal(t, byName["dropped"].ResolutionChoice, "dropped")
	_, err = s.HeraBoardFYIReceipt(role, "seed-commented")
	testutil.NoError(t, err)

	for _, name := range []string{"open", "deferred", "commented"} {
		t.Run("send back "+name, func(t *testing.T) {
			result := sendBack(t, s, role, byName[name], "upgraded-"+name, "not now")
			testutil.Equal(t, result.Outcome, "sent_back")
			testutil.Nil(t, result.Item.DeferredAt)
			testutil.ErrorIs(t, s.ResolveHeraBoardItem(role, result.ItemID, "agent", ""), db.ErrHeraBoardInvalid)
		})
	}
	t.Run("started is unchanged", func(t *testing.T) {
		testutil.Equal(t, sendBack(t, s, role, byName["started"], "upgraded-started", "no").Outcome, "invalid")
		testutil.NoError(t, s.ResolveHeraBoardItem(role, byName["started"].ID, "agent", ""))
	})
}
