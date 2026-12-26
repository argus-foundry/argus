package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/api"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/migrate"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/hera"
	"github.com/argus-foundry/argus/internal/inject/atomicfile"
	"github.com/argus-foundry/takk/embed"
)

// boardHumanID is the board principal Argus mints Decide sessions for. It owns
// the board's Settings page.
const boardHumanID = "argus-human"

type boardHost struct {
	server       *http.Server
	takk         *embed.Server
	endpointPath string
	serveDone    chan struct{}
	stopOnce     sync.Once
	endpoint     takkconn.Endpoint
}

func (d *Daemon) migrateBoardOnStartup(ctx context.Context, cfg config.BoardConfig, hostErr error) error {
	target := takkconn.MigrationTarget(cfg, d.boardDataDir)
	needed, err := migrate.NeedsRun(ctx, d.db, target)
	if err != nil {
		return migrate.Record(ctx, d.db, target, migrate.Report{}, err)
	}
	if !needed {
		return nil
	}
	if hostErr != nil {
		return migrate.Record(ctx, d.db, target, migrate.Report{}, hostErr)
	}
	if d.boardHost != nil {
		endpoint := d.boardHost.endpoint
		conn, err := takkconn.OpenLocal(d.boardDataDir, endpoint)
		if err != nil {
			return migrate.Record(ctx, d.db, target, migrate.Report{}, err)
		}
		_, err = migrate.Run(ctx, d.db, conn, target, endpoint.HumanID)
		return err
	}
	conn, endpoint, err := takkconn.OpenWithEndpoint(cfg)
	if err != nil {
		return migrate.Record(ctx, d.db, target, migrate.Report{}, err)
	}
	_, err = migrate.Run(ctx, d.db, conn, target, endpoint.HumanID)
	return err
}

// EnableBoardService is called before Serve by the daemon entry point. Private
// RPC fixtures can use a Daemon without starting the board listener.
func (d *Daemon) EnableBoardService() {
	d.boardDataDir = takkconn.DataDir()
}

func startBoard(ctx context.Context, cfg config.BoardConfig, dir string, trustedOrigins ...string) (*boardHost, error) {
	return startBoardWith(ctx, cfg, dir, nil, trustedOrigins...)
}

// startBoardWith is startBoard plus the store behind the board's Settings page.
// A nil store still mounts Takk's own settings; it just adds no Argus field.
func startBoardWith(ctx context.Context, cfg config.BoardConfig, dir string, store boardSettingsStore, trustedOrigins ...string) (*boardHost, error) {
	if cfg.URL != "" {
		slog.Info("[board] external endpoint configured, skipping embedded listener")
		return nil, nil
	}
	var listeners net.ListenConfig
	ln, err := listeners.Listen(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	page := &embed.SettingsPage{Owner: boardHumanID}
	if store != nil {
		page.Host = &boardHostSettings{store: store, runningPort: ln.Addr().(*net.TCPAddr).Port}
	}
	// Argus's administrator creates boards for coordinator roles explicitly.
	takk, err := embed.New(ctx, embed.Options{
		DataDir: dir, Theme: cfg.Theme,
		// argus/task is in the default kind list so a board follows the list: kinds the
		// human adds in Takk Settings reach agents without Argus writing per-board lists.
		Settings:       embed.Settings{AllowOverride: true, EnabledKinds: []string{"decision", "fyi", "action", "todo", board.TaskKind}},
		TrustedOrigins: trustedOrigins, TrustForwardedHeaders: len(trustedOrigins) != 0,
		SettingsPage:      page,
		TaskBoards:        &embed.TaskBoards{Kind: board.TaskKind, ExternalKeyPrefix: board.TaskBoardKeyPrefix},
		LocalFilesBaseURL: api.LocalFilesBaseURL,
	})
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("open Takk: %w", err)
	}
	endpointPath := filepath.Join(dir, takkconn.EndpointFileName)
	endpoint := takkconn.Endpoint{URL: "http://" + ln.Addr().String(), HumanID: boardHumanID}
	if err := bootstrapBoard(ctx, takk, dir, cfg.HumanName, endpoint, endpointPath); err != nil {
		_ = ln.Close()
		_ = takk.Close()
		return nil, err
	}
	host := &boardHost{
		server: &http.Server{
			Handler:           recoverBoard(takk),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
		takk: takk, endpointPath: endpointPath, serveDone: make(chan struct{}), endpoint: endpoint,
	}
	go func() {
		defer close(host.serveDone)
		if err := host.server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("[board] listener stopped unexpectedly", "err", err)
		}
	}()
	slog.Info("[board] embedded Takk listening", "url", endpoint.URL, "version", embed.Version, "theme", boardThemeLog(cfg.Theme))
	return host, nil
}

func bootstrapBoard(ctx context.Context, takk *embed.Server, dir, humanName string, endpoint takkconn.Endpoint, endpointPath string) error {
	tokenFile := filepath.Join(dir, takkconn.TokenFileName)
	var savedToken string
	info, err := os.Lstat(tokenFile)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			return errors.New("embedded board credential must be a regular file with mode 0600")
		}
		savedToken, err = takkconn.ReadToken(tokenFile)
		if err != nil {
			return err
		}
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("stat board credential: %w", err)
	}
	boot, err := takk.Bootstrap(ctx, embed.BootstrapOptions{
		AdministratorID: "argus", AdministratorToken: savedToken,
		HumanID: endpoint.HumanID, HumanName: humanName,
	})
	if err != nil {
		return fmt.Errorf("bootstrap Takk principals: %w", err)
	}
	if savedToken == "" {
		if err := atomicfile.Write(tokenFile, []byte(boot.AdministratorToken+"\n"), "write board credential"); err != nil {
			return err
		}
	}
	return atomicfile.WriteJSON(endpointPath, endpoint, "publish board endpoint")
}

func (h *boardHost) stop() {
	h.stopOnce.Do(func() {
		if err := os.Remove(h.endpointPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("[board] remove embedded endpoint", "err", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.server.Shutdown(ctx); err != nil {
			slog.Warn("[board] graceful HTTP shutdown", "err", err)
			_ = h.server.Close()
		}
		<-h.serveDone
		if err := h.takk.Close(); err != nil {
			slog.Warn("[board] close Takk", "err", err)
		}
		slog.Info("[board] embedded Takk stopped")
	})
}

func recoverBoard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracked := &boardResponse{ResponseWriter: w}
		defer func() {
			if failure := recover(); failure != nil {
				// Takk logs its own panic before converting it to ErrAbortHandler.
				if err, ok := failure.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
					slog.ErrorContext(r.Context(), "[board] request panicked", "stack", string(debug.Stack()))
				}
				if tracked.committed {
					panic(http.ErrAbortHandler)
				}
				http.Error(w, "board request failed", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(tracked, r)
	})
}

type boardResponse struct {
	http.ResponseWriter
	committed bool
}

func (w *boardResponse) WriteHeader(status int) {
	w.committed = w.committed || status >= 200
	w.ResponseWriter.WriteHeader(status)
}

func (w *boardResponse) Write(body []byte) (int, error) {
	w.committed = true
	return w.ResponseWriter.Write(body)
}

func (w *boardResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (d *Daemon) watchBoardNotices() {
	defer close(d.boardNoticeDone)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	service := d.heraNotifyService()
	for {
		select {
		case <-d.done:
			return
		case now := <-ticker.C:
			if !board.IsDisabled(d.board) {
				hera.DeliverBoardNotices(d.board, service)
			}
			d.notifier.Reconcile(now)
		}
	}
}

// boardThemeLog names the configured initial theme for the startup log. Takk
// ignores an empty or unknown value and uses its default.
func boardThemeLog(theme string) string {
	if theme == "" {
		return "(default)"
	}
	return theme
}
