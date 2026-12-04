// Package boardtest provisions disposable board backends for integration tests.
package boardtest

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

func Each(t *testing.T, run func(*testing.T, string)) {
	t.Helper()
	for _, name := range []string{"sqlite", "takk"} {
		t.Run(name, func(t *testing.T) { run(t, name) })
	}
}

func Open(t *testing.T, database *db.DB, backend string) board.Store {
	t.Helper()
	if backend == "sqlite" {
		return board.SQLite(database)
	}
	store, _ := Takk(t, database)
	return store
}

func Takk(t *testing.T, database *db.DB) (board.Store, *httptest.Server) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	embedded, err := embed.New(t.Context(), embed.Options{
		DataDir: t.TempDir(), Settings: embed.Settings{AllowOverride: true},
	})
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, embedded.Close()) })
	auth, err := embedded.Bootstrap(t.Context(), embed.BootstrapOptions{
		AdministratorID: "argus", HumanID: "argus-human", HumanName: "Aaron",
	})
	testutil.NoError(t, err)
	listener := httptest.NewServer(embedded)
	t.Cleanup(listener.Close)
	conn, err := client.New(listener.URL, auth.AdministratorToken, listener.Client())
	testutil.NoError(t, err)
	store, err := board.NewTakkStore(t.Context(), database, conn, "argus-human")
	testutil.NoError(t, err)
	return store, listener
}

func Drain(t *testing.T, store board.Store) {
	t.Helper()
	if bridge, ok := store.(interface{ DrainNotices(context.Context) error }); ok {
		testutil.NoError(t, bridge.DrainNotices(t.Context()))
	}
}
