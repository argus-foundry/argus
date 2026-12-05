package takkconn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testenv"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

func TestEnvScrubbed(t *testing.T) { testenv.AssertScrubbed(t) }

func TestLoadEndpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	testutil.NoError(t, os.MkdirAll(DataDir(), 0o700))
	path := filepath.Join(DataDir(), EndpointFileName)
	_, err := LoadEndpoint(config.BoardConfig{})
	testutil.ErrorIs(t, err, os.ErrNotExist)

	for _, tc := range []struct{ name, raw, want string }{
		{"broken JSON", `{`, "invalid board endpoint file"},
		{"off loopback", `{"url":"http://example.test:7745"}`, "loopback listener URL"},
		{"path prefix", `{"url":"http://127.0.0.1:7745/board"}`, "loopback listener URL"},
		{"query", `{"url":"http://127.0.0.1:7745?query=x"}`, "without credentials, query or fragment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))
			_, err := LoadEndpoint(config.BoardConfig{})
			testutil.Contains(t, errorText(err), tc.want)
		})
	}
}

func TestOpenBoardClient(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	testutil.NoError(t, os.MkdirAll(DataDir(), 0o700))
	for _, mode := range []string{"embedded", "external"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				testutil.Equal(t, r.Header.Get("Authorization"), "Bearer test-token")
				testutil.Equal(t, r.URL.Path, "/api/v1/boards")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()
			var cfg config.BoardConfig
			tokenFile := filepath.Join(DataDir(), TokenFileName)
			if mode == "external" {
				cfg.URL = srv.URL
				_, err := Open(cfg)
				testutil.Contains(t, errorText(err), "requires [board] token_file")
				cfg.TokenFile = "~/token"
				tokenFile = filepath.Join(home, "token")
			} else {
				_, err := Open(cfg)
				testutil.ErrorIs(t, err, os.ErrNotExist)
				raw, err := json.Marshal(Endpoint{URL: srv.URL, HumanID: "human"})
				testutil.NoError(t, err)
				testutil.NoError(t, os.WriteFile(filepath.Join(DataDir(), EndpointFileName), raw, 0o600))
			}
			_, err := Open(cfg)
			testutil.ErrorIs(t, err, os.ErrNotExist)
			testutil.NoError(t, os.WriteFile(tokenFile, []byte("a b\n"), 0o600))
			_, err = Open(cfg)
			testutil.Contains(t, errorText(err), "must contain one token")
			testutil.NoError(t, os.WriteFile(tokenFile, []byte("test-token\n"), 0o600))
			api, err := Open(cfg)
			if err != nil {
				t.Fatal(err)
			}
			_, err = api.ListBoards(t.Context(), client.BoardListQuery{})
			testutil.NoError(t, err)
		})
	}
}

func TestMigrationTargetThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	alias := filepath.Join(dir, "alias")
	real := t.TempDir()
	testutil.NoError(t, os.Symlink(real, alias))
	target := MigrationTarget(config.BoardConfig{}, filepath.Join(alias, "new", "takk"))
	expected, err := filepath.EvalSymlinks(real)
	testutil.NoError(t, err)
	testutil.Equal(t, target, "dir:"+filepath.Join(expected, "new", "takk"))
	testutil.Equal(t, MigrationTarget(config.BoardConfig{URL: "http://example.test/"}, real), "url:http://example.test")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.Header.Get("Authorization"), "Bearer scratch-token")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	endpoint := Endpoint{URL: srv.URL}
	_, err = OpenLocal(real, endpoint)
	testutil.ErrorIs(t, err, os.ErrNotExist)
	testutil.NoError(t, os.WriteFile(filepath.Join(real, TokenFileName), []byte("scratch-token\n"), 0o600))
	api, err := OpenLocal(real, endpoint)
	testutil.NoError(t, err)
	_, err = api.ListBoards(t.Context(), client.BoardListQuery{})
	testutil.NoError(t, err)
}

func TestHealth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, err := Health(t.Context(), config.BoardConfig{})
	testutil.ErrorIs(t, err, os.ErrNotExist)

	for _, tc := range []struct {
		name, wantErr string
		status        int
	}{
		{"healthy", "", http.StatusNoContent},
		{"unavailable", "HTTP 503", http.StatusServiceUnavailable},
		{"redirect", "HTTP 302", http.StatusFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				testutil.Equal(t, r.URL.Path, "/board/healthz")
				testutil.Equal(t, r.Header.Get("Authorization"), "")
				w.Header().Set(embed.VersionHeader, "test-version")
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			cfg := config.BoardConfig{URL: srv.URL + "/board", TokenFile: "~/missing"}
			version, err := Health(t.Context(), cfg)
			if tc.wantErr != "" {
				testutil.Contains(t, errorText(err), tc.wantErr)
				return
			}
			testutil.NoError(t, err)
			testutil.Equal(t, version, "test-version")
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err = Health(ctx, cfg)
			testutil.ErrorIs(t, err, context.Canceled)
		})
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
