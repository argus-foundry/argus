// Package boardtest provisions disposable board backends for integration tests.
package boardtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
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

func Takk(t *testing.T, database *db.DB, trustedOrigins ...string) (board.Store, *httptest.Server) {
	return embeddedTakk(t, database, false, nil, trustedOrigins)
}

// TakkForTUI publishes the daemon's discovery files in a disposable home.
// wrap can observe or temporarily fail HTTP requests in integration tests.
func TakkForTUI(t testing.TB, database *db.DB, wrap func(http.Handler) http.Handler) board.Store {
	t.Helper()
	store, _ := embeddedTakk(t, database, true, wrap, nil)
	return store
}

func embeddedTakk(t testing.TB, database *db.DB, discovery bool, wrap func(http.Handler) http.Handler, origins []string) (board.Store, *httptest.Server) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	embedded, err := embed.New(t.Context(), embed.Options{
		DataDir: t.TempDir(), Settings: embed.Settings{AllowOverride: true},
		TrustedOrigins: origins, TrustForwardedHeaders: len(origins) != 0,
	})
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, embedded.Close()) })
	auth, err := embedded.Bootstrap(t.Context(), embed.BootstrapOptions{
		AdministratorID: "argus", HumanID: "argus-human", HumanName: "Aaron",
	})
	testutil.NoError(t, err)
	var handler http.Handler = embedded
	if wrap != nil {
		handler = wrap(embedded)
	}
	listener := httptest.NewServer(handler)
	t.Cleanup(listener.Close)
	if discovery {
		dir := takkconn.DataDir()
		testutil.NoError(t, os.MkdirAll(dir, 0o700))
		endpoint, err := json.Marshal(takkconn.Endpoint{URL: listener.URL, HumanID: "argus-human"})
		testutil.NoError(t, err)
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, takkconn.EndpointFileName), endpoint, 0o600))
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, takkconn.TokenFileName), []byte(auth.AdministratorToken), 0o600))
		target := takkconn.MigrationTarget(config.BoardConfig{}, dir)
		testutil.NoError(t, database.SetBoardMigrationStatus(t.Context(), target, db.BoardMigrationMarker{Done: true}))
	}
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
