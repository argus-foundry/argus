package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

type fakeBoardStore struct {
	cfg     config.Config
	toml    bool
	written map[string]string
	err     error
}

func (f *fakeBoardStore) Config() config.Config         { return f.cfg }
func (f *fakeBoardStore) BoardPortFromConfigToml() bool { return f.toml }
func (f *fakeBoardStore) SetConfigValue(key, value string) error {
	if f.err != nil {
		return f.err
	}
	if f.written == nil {
		f.written = map[string]string{}
	}
	f.written[key] = value
	return nil
}

func newFakeBoardStore() *fakeBoardStore {
	return &fakeBoardStore{cfg: config.DefaultConfig()}
}

func portChange(t *testing.T, raw string) map[string]json.RawMessage {
	t.Helper()
	return map[string]json.RawMessage{boardPortKey: json.RawMessage(raw)}
}

func TestBoardHostSettingsRead(t *testing.T) {
	tests := []struct {
		name        string
		configure   func(*fakeBoardStore)
		running     int
		wantPending bool
		wantLocked  bool
	}{
		{"running matches effective", func(*fakeBoardStore) {}, config.DefaultBoardPort, false, false},
		{"stored port differs from running", func(f *fakeBoardStore) { f.cfg.Board.Port = 7800 }, config.DefaultBoardPort, true, false},
		{"config.toml defines the port", func(f *fakeBoardStore) { f.toml = true }, config.DefaultBoardPort, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeBoardStore()
			tc.configure(store)
			host := &boardHostSettings{store: store, runningPort: tc.running}
			view, err := host.ReadSettings(t.Context())
			testutil.NoError(t, err)
			testutil.Equal(t, len(view.Fields), 1)
			field := view.Fields[0]
			testutil.Equal(t, field.Key, boardPortKey)
			testutil.Equal(t, field.Type, "integer")
			testutil.Equal(t, field.RequiresRestart, true)
			testutil.Equal(t, field.RestartPending, tc.wantPending)
			testutil.Equal(t, field.Unavailable != "", tc.wantLocked)
			testutil.DeepEqual(t, field.Value, any(store.cfg.Board.Port))
			testutil.Contains(t, view.RestartMessage, "launchctl kickstart -k")
			testutil.Equal(t, strings.Contains(view.RestartMessage, "argus daemon restart"), false)
		})
	}
}

func TestBoardHostSettingsUpdate(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		toml      bool
		storeErr  error
		wantErr   string
		invalid   bool
		wantStore string
	}{
		{name: "valid port is stored", raw: "7800", wantStore: "7800"},
		{name: "lower bound", raw: "1024", wantStore: "1024"},
		{name: "upper bound", raw: "65535", wantStore: "65535"},
		{name: "privileged port", raw: "80", wantErr: "between 1024 and 65535", invalid: true},
		{name: "above range", raw: "65536", wantErr: "between 1024 and 65535", invalid: true},
		{name: "REST API port", raw: "7743", wantErr: "REST API port", invalid: true},
		{name: "MCP port", raw: "7742", wantErr: "MCP port", invalid: true},
		{name: "not a number", raw: `"abc"`, wantErr: "whole number", invalid: true},
		{name: "fractional", raw: "7800.5", wantErr: "whole number", invalid: true},
		{name: "defined in config.toml", raw: "7800", toml: true, wantErr: "config.toml", invalid: true},
		{name: "store failure is not a validation error", raw: "7800", storeErr: context.DeadlineExceeded, wantErr: "store board port"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeBoardStore()
			store.toml, store.err = tc.toml, tc.storeErr
			host := &boardHostSettings{store: store, runningPort: config.DefaultBoardPort}
			err := host.UpdateSettings(t.Context(), portChange(t, tc.raw))
			if tc.wantErr == "" {
				testutil.NoError(t, err)
				testutil.Equal(t, store.written[db.ConfigKeyBoardPort], tc.wantStore)
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
			testutil.Equal(t, errorsIsInvalid(err), tc.invalid)
			testutil.Equal(t, len(store.written), 0)
		})
	}
}

func TestBoardHostSettingsUpdateIgnoresUnrelatedKeys(t *testing.T) {
	store := newFakeBoardStore()
	host := &boardHostSettings{store: store, runningPort: config.DefaultBoardPort}
	testutil.NoError(t, host.UpdateSettings(t.Context(), map[string]json.RawMessage{"host.other": json.RawMessage("1")}))
	testutil.Equal(t, len(store.written), 0)
}

func errorsIsInvalid(err error) bool { return errors.Is(err, embed.ErrInvalid) }

// TestEmbeddedBoardSettingsPage drives the real embedded Takk Settings page
// with a real owner browser session: the gear link is present, the port field
// round-trips into Argus storage, the listener does not move, and theme (a
// Takk-owned setting) is saved by Takk itself.
func TestEmbeddedBoardSettingsPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := takkconn.DataDir()
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	cfg.HumanName = "Tester"

	host, err := startBoardWith(t.Context(), cfg, dir, database)
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	endpoint := host.endpoint

	page, err := http.Get(endpoint.URL + "/decide")
	testutil.NoError(t, err)
	raw, err := io.ReadAll(page.Body)
	testutil.NoError(t, err)
	testutil.NoError(t, page.Body.Close())
	testutil.Contains(t, string(raw), `id="settings-link"`)
	for _, asset := range []string{"/settings", "/settings/settings.js", "/settings/settings.css"} {
		resp, err := http.Get(endpoint.URL + asset)
		testutil.NoError(t, err)
		testutil.Equal(t, resp.StatusCode, http.StatusOK)
		testutil.NoError(t, resp.Body.Close())
	}

	owner, human := ownerSession(t, dir, host.endpoint)
	testutil.Equal(t, human.DisplayName, "Tester")

	view, err := owner.GetServerSettings(t.Context())
	testutil.NoError(t, err)
	found := false
	for _, field := range view.Fields {
		if field.Key == boardPortKey {
			found = true
			testutil.Equal(t, field.RequiresRestart, true)
		}
		// Takk's standalone-only controls would do nothing here: Argus owns the
		// embedded version and has its own [board.hint] thresholds.
		if field.Key == "update_check" || strings.HasPrefix(field.Key, "hint.") {
			t.Fatalf("embedded settings expose standalone field %s", field.Key)
		}
	}
	if !found {
		t.Fatalf("%s missing from %d fields", boardPortKey, len(view.Fields))
	}

	update, err := owner.UpdateServerSettings(t.Context(), client.SettingsChanges{
		boardPortKey: json.RawMessage("9100"), "theme": json.RawMessage(`"ink"`),
	})
	testutil.NoError(t, err)
	testutil.Contains(t, update.RestartMessage, config.BoardRestartCommand)
	testutil.Equal(t, strings.Contains(update.RestartMessage, "argus daemon restart"), false)
	stored := database.Config().Board.Port
	testutil.Equal(t, stored, 9100)
	testutil.Equal(t, host.takk.Theme(), "ink")

	_, err = owner.UpdateServerSettings(t.Context(), client.SettingsChanges{boardPortKey: json.RawMessage("80")})
	var apiErr *client.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("port 80 error = %v, want HTTP 400", err)
	}
	testutil.Equal(t, database.Config().Board.Port, 9100)
}

var ownerSessionSeq atomic.Int64

// ownerSession exchanges a Decide ticket for the owner's browser session, the
// same path the Argus proxy uses.
func ownerSession(t *testing.T, dir string, endpoint takkconn.Endpoint) (*client.Client, client.HumanSession) {
	t.Helper()
	admin, err := takkconn.OpenLocal(dir, endpoint)
	testutil.NoError(t, err)
	review, err := admin.CreateBoard(t.Context(), client.CreateBoardRequest{Name: fmt.Sprintf("Review %d", ownerSessionSeq.Add(1))})
	testutil.NoError(t, err)
	testutil.NoError(t, admin.SetMembership(t.Context(), review.ID, endpoint.HumanID, true))
	ticket, err := admin.CreateHumanTicket(t.Context(), client.HumanTicketRequest{
		PrincipalID: endpoint.HumanID, BoardIDs: []int64{review.ID},
	})
	testutil.NoError(t, err)
	jar, err := cookiejar.New(nil)
	testutil.NoError(t, err)
	browser, err := client.New(endpoint.URL, "", &http.Client{Jar: jar})
	testutil.NoError(t, err)
	session, err := browser.ExchangeHumanTicket(t.Context(), ticket.Ticket)
	testutil.NoError(t, err)
	return browser.WithCSRF(session.CSRF), session
}

// TestBoardDisplayNameSurvivesRestart: Takk owns the display name. Argus keeps
// passing [board] human_name to Bootstrap on every start, which must only seed
// the name and never overwrite one saved on the Settings page.
func TestBoardDisplayNameSurvivesRestart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := takkconn.DataDir()
	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	cfg.HumanName = "Seed Name"

	host, err := startBoardWith(t.Context(), cfg, dir, newFakeBoardStore())
	testutil.NoError(t, err)
	owner, human := ownerSession(t, dir, host.endpoint)
	testutil.Equal(t, human.DisplayName, "Seed Name")
	_, err = owner.UpdateServerSettings(t.Context(), client.SettingsChanges{"display_name": json.RawMessage(`"Aaron N."`)})
	testutil.NoError(t, err)
	host.stop()

	host, err = startBoardWith(t.Context(), cfg, dir, newFakeBoardStore())
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	_, human = ownerSession(t, dir, host.endpoint)
	testutil.Equal(t, human.DisplayName, "Aaron N.")
}
