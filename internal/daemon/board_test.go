package daemon

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/migrate/migrationtest"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/migrate"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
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
		if path == "/decide" {
			body, err := io.ReadAll(resp.Body)
			testutil.NoError(t, err)
			testutil.Contains(t, string(body), `data-local-files-base-url="/api/local-files"`)
		}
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

// Argus owns board visibility through the Hera rail, so the embedded board
// must not let anyone archive a role or task board in Takk.
func TestEmbeddedBoardRefusesArchivingArgusBoards(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	host, err := startBoard(t.Context(), cfg, takkconn.DataDir())
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	admin, err := takkconn.Open(cfg)
	testutil.NoError(t, err)
	for _, key := range []string{"argus:role:1", "argus:task:2"} {
		t.Run(key, func(t *testing.T) {
			created, err := admin.CreateBoard(t.Context(), client.CreateBoardRequest{Name: key[6:7] + "-board", ExternalKey: key})
			testutil.NoError(t, err)
			_, err = admin.ArchiveBoard(t.Context(), created.ID)
			var refused *client.Error
			testutil.True(t, errors.As(err, &refused))
			testutil.Equal(t, refused.StatusCode, http.StatusForbidden)
			stored, err := admin.GetBoard(t.Context(), created.ID)
			testutil.NoError(t, err)
			testutil.False(t, stored.Archived)
		})
	}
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

func TestBoardRecoveryAfterCommit(t *testing.T) {
	for _, write := range []struct {
		name   string
		commit func(http.ResponseWriter)
		status int
		body   string
	}{
		{"status", func(w http.ResponseWriter) { w.WriteHeader(http.StatusAccepted) }, http.StatusAccepted, ""},
		{"body", func(w http.ResponseWriter) { _, _ = w.Write([]byte("partial")) }, http.StatusOK, "partial"},
	} {
		t.Run(write.name, func(t *testing.T) {
			handler := recoverBoard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				write.commit(w)
				panic(http.ErrAbortHandler)
			}))
			resp := httptest.NewRecorder()
			defer func() {
				testutil.Equal(t, recover(), any(http.ErrAbortHandler))
				testutil.Equal(t, resp.Code, write.status)
				testutil.Equal(t, resp.Body.String(), write.body)
			}()
			handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		})
	}
}

func TestEmbeddedBoardStartupFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		body string
		mode os.FileMode
		port int
		want string
	}{
		{name: "invalid listener", port: -1, want: "listen:"},
		{name: "data directory is a file", file: ".", mode: 0o600, want: "open Takk:"},
		{name: "weak credential mode", file: takkconn.TokenFileName, body: "token", mode: 0o644, want: "mode 0600"},
		{name: "empty credential", file: takkconn.TokenFileName, mode: 0o600, want: "must contain one token"},
		{name: "unrecognized credential", file: takkconn.TokenFileName, body: "token", mode: 0o600, want: "bootstrap Takk principals:"},
		{name: "discovery path is a directory", file: takkconn.EndpointFileName, want: "publish board endpoint:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := takkconn.DataDir()
			path := filepath.Join(dir, tc.file)
			if tc.file != "" {
				if tc.mode == 0 {
					testutil.NoError(t, os.MkdirAll(path, 0o700))
				} else {
					testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
					testutil.NoError(t, os.WriteFile(path, []byte(tc.body), tc.mode))
					testutil.NoError(t, os.Chmod(path, tc.mode))
				}
			}
			cfg := config.DefaultConfig().Board
			cfg.Port = tc.port
			host, err := startBoard(t.Context(), cfg, dir)
			if host != nil {
				t.Cleanup(host.stop)
				t.Fatal("failed startup returned a live host")
			}
			if err == nil {
				t.Fatal("expected startup error")
			}
			testutil.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestServeWithBoard(t *testing.T) {
	for _, tc := range []struct {
		name, settings string
		wantHosted     bool
	}{
		{"embedded", "port = 0", true},
		{"migration", "port = 0\nbackend = 'takk'", true},
		{"failed", "port = -1\nbackend = 'takk'", false},
		{"occupied", "port = 0\nbackend = 'takk'", false},
		{"changed", "port = 0\nbackend = 'takk'", false},
		{"bad port", "port = -1", false},
		{"external", "url = 'http://127.0.0.1:7337'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			database, err := db.Open(db.DefaultPath())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { testutil.NoError(t, database.Close()) })
			var item *db.HeraBoardItem
			if tc.name == "migration" || tc.name == "changed" {
				orch, err := database.CreateHeraOrchestrator("Import at startup", "")
				testutil.NoError(t, err)
				role, err := database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator})
				testutil.NoError(t, err)
				item, err = migrationtest.Post(database, role.ID, "fyi", "Legacy item", "History")
				testutil.NoError(t, err)
			}
			if tc.name == "occupied" || tc.name == "changed" {
				ctx := t.Context()
				host, err := startBoard(ctx, config.BoardConfig{HumanName: "Aaron"}, takkconn.DataDir())
				testutil.NoError(t, err)
				t.Cleanup(host.stop)
				conn, err := takkconn.OpenLocal(takkconn.DataDir(), host.endpoint)
				testutil.NoError(t, err)
				empty, err := conn.ListBoards(t.Context(), client.BoardListQuery{})
				testutil.NoError(t, err)
				testutil.Equal(t, len(empty.Boards), 0)

				if tc.name == "changed" {
					_, err = migrate.Run(ctx, database, conn, takkconn.MigrationTarget(config.BoardConfig{}, takkconn.DataDir()), host.endpoint.HumanID)
					testutil.NoError(t, err)
					err = migrationtest.EditBody(database, item.ID, "Legacy changed")
					testutil.NoError(t, err)
				} else {
					b, err := conn.CreateBoard(ctx, client.CreateBoardRequest{Name: "Existing Takk board"})
					testutil.NoError(t, err)
					_, err = conn.PostItem(ctx, b.ID, client.PostInput{Kind: "fyi", Subject: "Existing Takk item"})
					testutil.NoError(t, err)
				}
				host.stop()
			}
			testutil.NoError(t, os.WriteFile(filepath.Join(db.DataDir(), config.FileName), []byte("[board]\n"+tc.settings+"\n"), 0o600))
			var daemonLog *os.File
			if tc.name == "occupied" {
				daemonLog, err = os.CreateTemp(t.TempDir(), "daemon.log")
				testutil.NoError(t, err)
				previous := slog.Default()
				slog.SetDefault(slog.New(slog.NewTextHandler(daemonLog, nil)))
				t.Cleanup(func() {
					slog.SetDefault(previous)
					testutil.NoError(t, daemonLog.Close())
				})
			}
			d := New(database)
			d.usageBudgetProbe = nil
			d.codexProbe = nil
			d.EnableBoardService()
			sockPath := filepath.Join(t.TempDir(), "test.sock")
			serveErr := serveTestServer(t, d, sockPath)
			waitForSocket(t, sockPath)
			var resp PongResp
			testutil.NoError(t, dialRPC(t, sockPath).Call("Daemon.Ping", &Empty{}, &resp))
			testutil.True(t, resp.OK)

			if tc.wantHosted {
				version, err := takkconn.Health(t.Context(), database.Config().Board)
				testutil.NoError(t, err)
				testutil.Equal(t, version, embed.Version)
			}
			cfg := database.Config().Board
			if tc.name == "embedded" {
				marker, err := database.BoardMigrationStatus(t.Context(), takkconn.MigrationTarget(cfg, takkconn.DataDir()))
				testutil.NoError(t, err)
				testutil.True(t, marker.Done)
				conn, err := takkconn.Open(cfg)
				testutil.NoError(t, err)
				counts, err := conn.BoardCounts(t.Context(), nil)
				testutil.NoError(t, err)
				testutil.Equal(t, len(counts.Boards), 0)
				boards, err := conn.ListBoards(t.Context(), client.BoardListQuery{})
				testutil.NoError(t, err)
				testutil.Equal(t, len(boards.Boards), 0)
			}
			if tc.name == "migration" {
				store, err := board.Open(t.Context(), database, cfg)
				testutil.NoError(t, err)
				items, err := store.ListHeraBoardItems(item.RoleID, true)
				testutil.NoError(t, err)
				testutil.DeepEqual(t, items, []*db.HeraBoardItem{item})
			}
			if tc.name == "failed" || tc.name == "occupied" || tc.name == "changed" {
				marker, err := database.BoardMigrationStatus(t.Context(), takkconn.MigrationTarget(cfg, takkconn.DataDir()))
				testutil.NoError(t, err)
				testutil.Equal(t, marker.Done, false)
				want := map[string]string{"failed": "listen", "occupied": "already contains item"}
				if tc.name == "changed" {
					want["changed"] = fmt.Sprintf("import item %d:", item.ID)
				}
				testutil.Contains(t, marker.Error, want[tc.name])
				_, endpointErr := takkconn.LoadEndpoint(cfg)
				testutil.ErrorIs(t, endpointErr, os.ErrNotExist)
				_, err = board.Open(t.Context(), database, cfg)
				testutil.ErrorIs(t, err, board.ErrBoardUnavailable)
			}
			d.Shutdown()
			select {
			case err := <-serveErr:
				testutil.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("Serve did not stop")
			}
			testutil.Equal(t, d.boardHost != nil, tc.wantHosted)
			if tc.name == "occupied" || tc.name == "changed" {
				_, _, err := d.board.HeraBoardRailUnread(0)
				testutil.ErrorIs(t, err, board.ErrBoardUnavailable)
				if tc.name == "occupied" {
					testutil.Contains(t, err.Error(), "already contains item")
					logs, err := os.ReadFile(daemonLog.Name())
					testutil.NoError(t, err)
					testutil.Contains(t, string(logs), `level=ERROR msg="[board] board unavailable after migration failure"`)
				} else {
					testutil.Contains(t, err.Error(), fmt.Sprintf("import item %d:", item.ID))
				}
			}
			_, err = os.Stat(filepath.Join(takkconn.DataDir(), takkconn.EndpointFileName))
			testutil.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func TestEmbeddedBoardThemeConfig(t *testing.T) {
	cases := []struct {
		name, theme, want string
	}{
		{"default when unset", "", `data-theme="prism"`},
		{"configured theme", "ink", `data-theme="ink"`},
		{"unknown theme falls back", "no-such-theme", `data-theme="prism"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			cfg := config.DefaultConfig().Board
			cfg.Port = 0
			cfg.Theme = tc.theme
			host, err := startBoard(t.Context(), cfg, takkconn.DataDir())
			testutil.NoError(t, err)
			t.Cleanup(host.stop)
			resp, err := http.Get(host.endpoint.URL + "/decide")
			testutil.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			testutil.NoError(t, err)
			testutil.Contains(t, string(body), tc.want)
			css, err := http.Get(host.endpoint.URL + "/decide/themes.css")
			testutil.NoError(t, err)
			testutil.NoError(t, css.Body.Close())
			testutil.Equal(t, css.StatusCode, http.StatusOK)
		})
	}
}

func TestEmbeddedBoardSavedThemeWinsOverConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := takkconn.DataDir()
	testutil.NoError(t, os.MkdirAll(dir, 0o700))
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte("theme = \"ink\"\n"), 0o600))
	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	cfg.Theme = "system"
	host, err := startBoard(t.Context(), cfg, dir)
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	resp, err := http.Get(host.endpoint.URL + "/decide")
	testutil.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	testutil.NoError(t, err)
	testutil.Contains(t, string(body), `data-theme="ink"`)
}
