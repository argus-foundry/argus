package board

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/embed"
)

func TestTakkFactoryUsesEndpointHuman(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	server, err := embed.New(t.Context(), embed.Options{DataDir: t.TempDir()})
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, server.Close()) })
	auth, err := server.Bootstrap(t.Context(), embed.BootstrapOptions{
		AdministratorID: administrator, HumanID: "custom-human", HumanName: "Aaron",
	})
	testutil.NoError(t, err)
	listener := httptest.NewServer(server)
	t.Cleanup(listener.Close)
	endpoint, err := json.Marshal(takkconn.Endpoint{URL: listener.URL, HumanID: auth.HumanID})
	testutil.NoError(t, err)
	dir := takkconn.DataDir()
	testutil.NoError(t, os.MkdirAll(dir, 0o700))
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, takkconn.EndpointFileName), endpoint, 0o600))
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, takkconn.TokenFileName), []byte(auth.AdministratorToken), 0o600))

	cfg := config.BoardConfig{}
	_, err = Open(t.Context(), database, cfg)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	target := takkconn.MigrationTarget(cfg, dir)
	testutil.NoError(t, database.SetBoardMigrationStatus(t.Context(), target, db.BoardMigrationMarker{Error: "item 42 differs"}))
	_, err = Open(t.Context(), database, cfg)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Contains(t, err.Error(), "item 42 differs")
	testutil.NoError(t, database.SetBoardMigrationStatus(t.Context(), target, db.BoardMigrationMarker{Done: true}))
	s, err := Open(t.Context(), database, cfg)
	testutil.NoError(t, err)
	role := coordinator(t, database, "custom endpoint")
	item, err := s.PostHeraBoardItem(role, "decision", "Decision", "")
	testutil.NoError(t, err)
	answers, err := s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{{
		ActionID: "custom-human-answer", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Choice: "other", Note: "Proceed.",
	}})
	testutil.NoError(t, err)
	testutil.Equal(t, answers[0].Outcome, "resolved")
	receipt, err := s.HeraBoardFYIReceipt(role, "custom-human-answer")
	testutil.NoError(t, err)
	testutil.Equal(t, receipt.Item.ResolvedBy, "human")
}

func TestTakkFactoryReportsUnavailableWhenVerifiedTargetDisappears(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	cfg := config.BoardConfig{}
	takkTarget := takkconn.MigrationTarget(cfg, takkconn.DataDir())
	testutil.NoError(t, database.SetBoardMigrationStatus(t.Context(), takkTarget, db.BoardMigrationMarker{Done: true}))
	_, err = Open(t.Context(), database, cfg)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Contains(t, err.Error(), "read board endpoint")
	testutil.NoError(t, database.Close())
	_, err = Open(t.Context(), database, cfg)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Contains(t, err.Error(), "read migration status")
}

func TestForServerWarnsWhenExternalTakkIsUnavailable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	cfg := config.BoardConfig{URL: "http://127.0.0.1:7745", TokenFile: filepath.Join(t.TempDir(), "missing-token")}
	target := takkconn.MigrationTarget(cfg, "")
	testutil.NoError(t, database.SetBoardMigrationStatus(t.Context(), target, db.BoardMigrationMarker{Done: true}))
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	store := ForServer(t.Context(), database, cfg, nil)
	_, _, err = store.HeraBoardRailUnread(0)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Contains(t, logs.String(), `level=WARN msg="[board] external Takk unavailable"`)
}
