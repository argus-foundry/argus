package daemon

import (
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

func TestEmbeddedBoardLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := takkconn.DataDir()
	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	cfg.HumanName = "Tester"

	host, err := startBoard(t.Context(), cfg, dir)
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	endpoint, err := takkconn.LoadEndpoint(cfg)
	testutil.NoError(t, err)
	version, err := takkconn.Health(t.Context(), cfg)
	testutil.NoError(t, err)
	testutil.Equal(t, version, embed.Version)
	for _, path := range []string{"/decide", "/decide/app.js"} {
		resp, err := http.Get(endpoint.URL + path)
		testutil.NoError(t, err)
		testutil.Equal(t, resp.StatusCode, http.StatusOK)
		testutil.NoError(t, resp.Body.Close())
	}
	info, err := os.Stat(filepath.Join(dir, takkconn.TokenFileName))
	testutil.NoError(t, err)
	testutil.Equal(t, info.Mode().Perm(), 0o600)
	_, err = os.Stat(filepath.Join(dir, "serve.lock"))
	testutil.Equal(t, errors.Is(err, os.ErrNotExist), true)
	admin, err := takkconn.Open(cfg)
	testutil.NoError(t, err)
	board, err := admin.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "Coordinator"})
	testutil.NoError(t, err)
	testutil.NoError(t, admin.SetMembership(t.Context(), board.ID, endpoint.HumanID, true))
	ticket, err := admin.CreateHumanTicket(t.Context(), client.HumanTicketRequest{
		PrincipalID: endpoint.HumanID, BoardIDs: []int64{board.ID},
	})
	testutil.NoError(t, err)
	jar, err := cookiejar.New(nil)
	testutil.NoError(t, err)
	browser, err := client.New(endpoint.URL, "", &http.Client{Jar: jar})
	testutil.NoError(t, err)
	human, err := browser.ExchangeHumanTicket(t.Context(), ticket.Ticket)
	testutil.NoError(t, err)
	testutil.Equal(t, human.DisplayName, cfg.HumanName)

	tokenFile := filepath.Join(dir, takkconn.TokenFileName)
	before, err := os.ReadFile(tokenFile)
	testutil.NoError(t, err)
	host.stop()
	_, err = takkconn.Health(t.Context(), cfg)
	testutil.Equal(t, errors.Is(err, os.ErrNotExist), true)
	_, err = admin.ListBoards(t.Context(), client.BoardListQuery{})
	if err == nil {
		t.Fatal("embedded listener still serving after shutdown")
	}

	host, err = startBoard(t.Context(), cfg, dir)
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	after, err := os.ReadFile(tokenFile)
	testutil.NoError(t, err)
	if string(before) != string(after) {
		t.Fatal("administrator credential changed on restart")
	}
	admin, err = takkconn.Open(cfg)
	testutil.NoError(t, err)
	stored, err := admin.GetBoard(t.Context(), board.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, stored.ID, board.ID)
}

func TestExternalBoardSkipsHosting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := takkconn.DataDir()
	cfg := config.DefaultConfig().Board
	cfg.URL = "http://127.0.0.1:9999"
	host, err := startBoard(t.Context(), cfg, dir)
	testutil.NoError(t, err)
	if host != nil {
		t.Fatal("external mode created an embedded server")
	}
	_, err = os.Stat(dir)
	testutil.Equal(t, errors.Is(err, os.ErrNotExist), true)
}

func TestBoardRecovery(t *testing.T) {
	for _, failure := range []struct {
		name       string
		panicValue any
	}{
		{"panic", "unexpected failure"},
		{"Takk abort", http.ErrAbortHandler},
	} {
		t.Run(failure.name, func(t *testing.T) {
			handler := recoverBoard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				panic(failure.panicValue)
			}))
			resp := httptest.NewRecorder()
			handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			testutil.Equal(t, resp.Code, http.StatusInternalServerError)
		})
	}
}
