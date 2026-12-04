package doctor

import (
	"net/http"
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

func TestCheckBoardExternal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		name, version, want string
		status              int
	}{
		{"versioned", "v1.2.3", "REACHABLE (version v1.2.3)", http.StatusNoContent},
		{"unknown version", "", "REACHABLE (version unknown)", http.StatusNoContent},
		{"unavailable", "", "UNAVAILABLE (board health returned HTTP 503)", http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				testutil.Equal(t, r.Header.Get("Authorization"), "")
				testutil.Equal(t, r.URL.Path, "/board/healthz")
				w.Header().Set(embed.VersionHeader, tc.version)
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			cfg := config.BoardConfig{URL: srv.URL + "/board", TokenFile: "~/missing"}
			testutil.Contains(t, CheckBoard(t.Context(), cfg), tc.want)
		})
	}
}

func TestOpenExternalBoardClient(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	testutil.NoError(t, os.WriteFile(filepath.Join(home, "token"), []byte("test-token\n"), 0o600))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.Header.Get("Authorization"), "Bearer test-token")
		testutil.Equal(t, r.URL.Path, "/api/v1/boards")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	api, err := takkconn.Open(config.BoardConfig{URL: srv.URL, TokenFile: "~/token"})
	testutil.NoError(t, err)
	_, err = api.ListBoards(t.Context(), client.BoardListQuery{})
	testutil.NoError(t, err)
}
