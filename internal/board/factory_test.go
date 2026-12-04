package board

import (
	"encoding/json"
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

	s, err := Open(t.Context(), database, config.BoardConfig{Backend: "takk"})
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
