package daemon

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDaemonDecideBackends(t *testing.T) {
	for _, backend := range []string{"sqlite", "takk"} {
		t.Run(backend, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			database, err := db.Open(db.DefaultPath())
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, database.Close()) })
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			testutil.NoError(t, err)
			port := listener.Addr().(*net.TCPAddr).Port
			testutil.NoError(t, listener.Close())
			conf := fmt.Sprintf("[board]\nbackend = %q\nport = 0\n[api]\nenabled = true\nhttp_port = %d\n[kb]\nenabled = false\n[resident]\nenabled = false\n", backend, port)
			testutil.NoError(t, os.WriteFile(filepath.Join(db.DataDir(), config.FileName), []byte(conf), 0o600))
			orch, err := database.CreateHeraOrchestrator("Decide wiring", "")
			testutil.NoError(t, err)
			_, err = database.CreateHeraRole(db.CreateHeraRoleInput{
				OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
			})
			testutil.NoError(t, err)

			d := New(database)
			d.EnableBoardService()
			d.usageBudgetProbe = nil
			d.codexProbe = nil
			socketDir, err := os.MkdirTemp("", "argus-decide-")
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, os.RemoveAll(socketDir)) })
			socket := filepath.Join(socketDir, "d.sock")
			serveTestServer(t, d, socket)
			waitForSocket(t, socket)
			var pong PongResp
			testutil.NoError(t, dialRPC(t, socket).Call("Daemon.Ping", &Empty{}, &pong))
			d.mu.Lock()
			origin := fmt.Sprintf("http://127.0.0.1:%d", d.apiPort)
			d.mu.Unlock()

			token, err := os.ReadFile(filepath.Join(db.DataDir(), "api-token"))
			testutil.NoError(t, err)
			client := &http.Client{Timeout: 5 * time.Second}
			call := func(method, path, body, bearer string, want int) (string, []*http.Cookie) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), method, origin+path, strings.NewReader(body))
				testutil.NoError(t, err)
				req.Header.Set("Origin", origin)
				if bearer != "" {
					req.Header.Set("Authorization", "Bearer "+bearer)
				}
				res, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close() //nolint:errcheck // read to EOF below
				data, err := io.ReadAll(res.Body)
				testutil.NoError(t, err)
				testutil.Equal(t, res.StatusCode, want)
				return string(data), res.Cookies()
			}
			page, _ := call("GET", "/decide", "", "", http.StatusOK)
			link, _ := call("POST", "/api/hera/board/decision-link", "{}", strings.TrimSpace(string(token)), http.StatusOK)
			var launch struct{ Ticket, URL string }
			testutil.NoError(t, json.Unmarshal([]byte(link), &launch))
			if backend == "sqlite" {
				testutil.Contains(t, page, `id="decision-logic"`)
				testutil.True(t, launch.Ticket != "")
				exchange, _ := call("POST", "/api/hera/board/decision-session", fmt.Sprintf(`{"ticket":%q}`, launch.Ticket), "", http.StatusOK)
				var session struct{ Session string }
				testutil.NoError(t, json.Unmarshal([]byte(exchange), &session))
				rows, _ := call("GET", "/api/hera/board/decision-navigation", "", session.Session, http.StatusOK)
				testutil.Contains(t, rows, "Decide wiring")
				return
			}
			testutil.Contains(t, page, `src="/decide/app.js"`)
			app, _ := call("GET", "/decide/app.js", "", "", http.StatusOK)
			testutil.Contains(t, app, "/human-sessions")
			dest, err := url.Parse(launch.URL)
			testutil.NoError(t, err)
			fragment, err := url.ParseQuery(dest.Fragment)
			testutil.NoError(t, err)
			_, cookies := call("POST", "/api/v1/human-sessions", fmt.Sprintf(`{"ticket":%q}`, fragment.Get("ticket")), "", http.StatusCreated)
			testutil.Equal(t, len(cookies), 1)
			testutil.Equal(t, cookies[0].Name, "board_review")
			call("POST", "/api/hera/board/decision-session", "{}", "", http.StatusNotFound)
		})
	}
}
