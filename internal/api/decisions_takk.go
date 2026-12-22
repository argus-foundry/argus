package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
	"golang.org/x/sync/singleflight"
)

const (
	takkDecideSyncTimeout   = 4 * time.Second
	takkReplyUploadLimit    = 26 << 20 // Leave room for Takk to enforce its 25 MiB image limit.
	takkReplyUploadTooLarge = "Image upload exceeds 26 MiB"
	takkIdentifier          = `[A-Za-z0-9_-]{1,128}`
	takkCurrentSession      = "/api/v1/human-sessions/current"
)

type decideVersionObserver interface {
	Version(context.Context) (int64, error)
	Close() error
}

type takkDecideNavigation struct {
	observer decideVersionObserver
	version  atomic.Int64
	refresh  singleflight.Group
	gate     chan struct{}
	rows     []heramodel.BoardCoordinator // last successful publication, guarded by gate
}

func (n *takkDecideNavigation) lock(ctx context.Context) (func(), error) {
	select {
	case n.gate <- struct{}{}:
		return func() { <-n.gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

var (
	nativeBoardRoute = regexp.MustCompile(`^/api/hera/(roles/[^/]+/)?board(/|$)`)
	// Takk's Settings Kinds section (v0.10.0): list, add, then change or delete one
	// kind by key. Keys are lowercase letters, digits, "-" and "_" and may be
	// namespaced ("local/review"). Takk still requires the owner's browser session.
	takkKindSettingRoute  = regexp.MustCompile(`^/api/v1/settings/kinds/[a-z][a-z0-9_-]{0,39}(/[a-z][a-z0-9_-]{0,39})?$`)
	takkItemRoute         = regexp.MustCompile(`^/api/v1/items/[1-9][0-9]*$`)
	takkItemChangeRoute   = regexp.MustCompile(`^/api/v1/items/[1-9][0-9]*/change$`)
	takkAttentionRoute    = regexp.MustCompile(`^/api/v1/items/[1-9][0-9]*/attention$`)
	takkItemsRoute        = regexp.MustCompile(`^/api/v1/boards/[1-9][0-9]*/items$`)
	takkResponsesRoute    = regexp.MustCompile(`^/api/v1/boards/[1-9][0-9]*/responses$`)
	takkReplyUploadRoute  = regexp.MustCompile(`^/api/v1/boards/[1-9][0-9]*/items/[1-9][0-9]*/reply-attachments/` + takkIdentifier + `$`)
	takkReceiptImageRoute = regexp.MustCompile(`^/api/v1/boards/[1-9][0-9]*/receipts/` + takkIdentifier + `/` + takkIdentifier + `/attachments/` + takkIdentifier + `$`)
)

// SetTakkDecide selects the Takk page before serving HTTP. An empty endpoint
// leaves the page unavailable when no listener is running.
func (s *Server) SetTakkDecide(endpoint string) error {
	s.takkDecideProxy = nil
	s.takkDecideError = ""
	if endpoint == "" {
		return nil
	}
	target, err := url.Parse(endpoint)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") ||
		(!strings.EqualFold(target.Hostname(), "localhost") && !net.ParseIP(target.Hostname()).IsLoopback()) ||
		target.User != nil || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" {
		s.takkDecideError = "Decide requires a loopback Takk server"
		return errors.New("loopback HTTP(S) endpoint required for Takk Decide")
	}
	navigation := &takkDecideNavigation{gate: make(chan struct{}, 1)}
	if s.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), takkDecideSyncTimeout)
		defer cancel()
		observer, err := s.db.ObserveDataVersion(ctx)
		if err != nil {
			return err
		}
		if observer != nil {
			navigation.observer = observer
		}
	}
	s.takkNavigation = navigation
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err == nil && strings.EqualFold(host, "localhost") {
			// Resolve localhost within loopback even if the host resolver
			// is overridden. Keep localhost as the TLS server name.
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
			if err == nil {
				return conn, nil
			}
			address = net.JoinHostPort("::1", port)
		}
		return dialer.DialContext(ctx, network, address)
	}
	s.takkDecideProxy = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Host = p.In.Host
			p.Out.Header.Del("Authorization")
			p.Out.Header.Del("Cookie")
			if cookie, err := p.In.Cookie("board_review"); err == nil {
				p.Out.AddCookie(cookie)
			}
			p.SetXForwarded()
			// Tailscale Serve terminates HTTPS on loopback. Takk binds
			// its HttpOnly cookie to the browser origin and checks it
			// against rebuilt forwarding headers. Ignore protocol
			// assertions from direct remote callers.
			if p.In.Header.Get("X-Forwarded-Proto") == "https" && remoteIsLoopback(p.In) {
				p.Out.Header.Set("X-Forwarded-Proto", "https")
			}
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Cache-Control")
			response.Header.Del("Referrer-Policy")
			setDecideLocalFileCookie(response)
			uxlog.Log("[decide] Takk %s %s status=%d", response.Request.Method, response.Request.URL.Path, response.StatusCode)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			uxlog.Log("[decide] Takk %s %s failed: %v", r.Method, r.URL.Path, err)
			writeCodedErr(w, http.StatusBadGateway, "board_unavailable", "Board unavailable")
		},
	}
	return nil
}

func takkDecideRoute(method, path string) bool {
	switch path {
	case "/decide", "/decide/", "/decide/app.js", "/decide/markup.js", "/decide/transport.js",
		"/decide/style.css", "/decide/local-paths.js", "/decide/local-paths.css", "/decide/changes.js",
		"/decide/theme.js", "/decide/themes.css", "/decide/custom-themes.css":
		return method == http.MethodGet || method == http.MethodHead
	case "/settings", "/settings/settings.js", "/settings/settings.css", "/settings/settings-kinds.js":
		return method == http.MethodGet || method == http.MethodHead
	case "/api/v1/settings/kinds":
		return method == http.MethodGet || method == http.MethodPost
	case "/api/v1/settings":
		return method == http.MethodGet || method == http.MethodPatch
	case "/api/v1/boards", "/api/v1/events", takkCurrentSession, "/api/v1/search":
		return method == http.MethodGet
	case "/api/v1/human-sessions":
		return method == http.MethodPost
	}
	if takkKindSettingRoute.MatchString(path) {
		return method == http.MethodPatch || method == http.MethodDelete
	}
	switch method {
	case http.MethodGet:
		return takkItemsRoute.MatchString(path) || takkItemRoute.MatchString(path) ||
			takkItemChangeRoute.MatchString(path) || takkReceiptImageRoute.MatchString(path)
	case http.MethodPatch:
		// Takk authorizes redaction-only item PATCHes for browser reviewers.
		return takkAttentionRoute.MatchString(path) || takkItemRoute.MatchString(path)
	case http.MethodPost:
		return takkResponsesRoute.MatchString(path)
	case http.MethodPut:
		return takkReplyUploadRoute.MatchString(path)
	}
	return false
}

// SetBoardDisabled records the [board] enabled = false off switch before
// serving. Every board route then answers with a distinct disabled response.
func (s *Server) SetBoardDisabled(disabled bool) { s.boardDisabled = disabled }

// BoardDisabledMessage is the explanation every disabled-board response carries.
const BoardDisabledMessage = "Board disabled in config ([board] enabled = false)"

const boardDisabledPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
	`<title>Board disabled</title><body style="font:16px system-ui;max-width:32rem;margin:15vh auto;padding:0 16px">` +
	`<h1>Board disabled</h1><p>The board is turned off in this Argus install: <code>[board] enabled = false</code> in ` +
	`<code>~/.argus/config.toml</code>.</p><p>Remove that line (or set it to <code>true</code>) and restart the Argus daemon to turn it back on.</p>`

// writeBoardDisabled answers a board route when the board is switched off:
// 503 with a JSON body naming the setting, or a short page for browser pages.
func writeBoardDisabled(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if r.Method == http.MethodGet && (path == "/decide" || path == "/decide/" || path == "/settings" || path == "/settings/") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(boardDisabledPage))
		return
	}
	writeCodedErr(w, http.StatusServiceUnavailable, "board_disabled", BoardDisabledMessage)
}

func (s *Server) takkDecideMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if s.boardDisabled && (nativeBoardRoute.MatchString(path) ||
			path == "/decide" || strings.HasPrefix(path, "/decide/") ||
			path == "/settings" || strings.HasPrefix(path, "/settings/") ||
			path == "/api/v1" || strings.HasPrefix(path, "/api/v1/")) {
			w.Header().Set("Cache-Control", "no-store")
			writeBoardDisabled(w, r)
			return
		}
		if nativeBoardRoute.MatchString(path) {
			w.Header().Set("Cache-Control", "no-store")
		}
		switch {
		case path == "/decide", strings.HasPrefix(path, "/decide/"),
			path == "/settings", strings.HasPrefix(path, "/settings/"),
			path == "/api/v1", strings.HasPrefix(path, "/api/v1/"),
			path == "/api/hera/board/decision-session", path == "/api/hera/board/decision-events":
			// Retired Decide endpoints also return 404 instead of the dashboard HTML.
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			if r.URL.EscapedPath() != path || !takkDecideRoute(r.Method, path) {
				http.NotFound(w, r)
				return
			}
			if s.takkDecideProxy == nil {
				s.writeTakkDecideUnavailable(w)
				return
			}
			if r.Method == http.MethodPut && takkReplyUploadRoute.MatchString(path) && !readTakkReplyUpload(w, r) {
				return
			}
			_, cookieErr := r.Cookie("board_review")
			if strings.HasPrefix(path, "/api/v1/") && (cookieErr == nil || path == "/api/v1/human-sessions") {
				if err := s.refreshTakkDecideNavigation(r.Context()); err != nil {
					uxlog.Log("[decide] Takk navigation refresh failed: %v", err)
					writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
					return
				}
			}
			s.takkDecideProxy.ServeHTTP(w, r)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// Buffer the bounded upload so an oversized chunked body receives a 413 here
// before the proxy sends any of it to Takk.
func readTakkReplyUpload(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength > takkReplyUploadLimit {
		uxlog.Log("[decide] Takk reply upload exceeds proxy limit")
		writeCodedErr(w, http.StatusRequestEntityTooLarge, "reply_image_too_large", takkReplyUploadTooLarge)
		return false
	}
	body := http.MaxBytesReader(w, r.Body, takkReplyUploadLimit)
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		uxlog.Log("[decide] Takk reply upload read failed: %v", err)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeCodedErr(w, http.StatusRequestEntityTooLarge, "reply_image_too_large", takkReplyUploadTooLarge)
		} else {
			writeCodedErr(w, http.StatusBadRequest, "invalid_request", "Could not read image upload")
		}
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return true
}

func (s *Server) writeTakkDecideUnavailable(w http.ResponseWriter) {
	if s.boardDisabled {
		writeCodedErr(w, http.StatusServiceUnavailable, "board_disabled", BoardDisabledMessage)
		return
	}
	if s.takkDecideError != "" {
		writeCodedErr(w, http.StatusServiceUnavailable, "decide_loopback_required", s.takkDecideError)
		return
	}
	writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
}

func (s *Server) refreshTakkDecideNavigation(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, takkDecideSyncTimeout)
	defer cancel()
	navigation := s.takkNavigation
	if navigation.observer == nil {
		return s.publishTakkDecideNavigation(ctx)
	}
	required, err := navigation.observer.Version(ctx)
	if err != nil {
		return err
	}
	// Coalesce bursts across versions. If a request saw a change after
	// the shared refresh began, only one replacement refresh starts.
	for navigation.version.Load() < required {
		if err := ctx.Err(); err != nil {
			return err
		}
		pending := navigation.refresh.DoChan("rail", func() (any, error) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), takkDecideSyncTimeout)
			defer cancel()
			return nil, s.publishTakkDecideNavigation(ctx)
		})
		select {
		case result := <-pending:
			if result.Err != nil {
				return result.Err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

func (s *Server) publishTakkDecideNavigation(ctx context.Context) error {
	store, ok := s.board.(interface {
		RefreshDecideNavigation(context.Context, []heramodel.BoardCoordinator) error
	})
	if !ok {
		return errors.New("board navigation unavailable for Takk Decide")
	}
	navigation := s.takkNavigation
	unlock, err := navigation.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	var version int64
	if navigation.observer != nil {
		// Sample before reading the rail so a concurrent commit never marks
		// an older snapshot as covering a newer database version.
		version, err = navigation.observer.Version(ctx)
		if err != nil || version == navigation.version.Load() {
			return err
		}
	}
	rows, err := s.decisionBoardRows()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(rows, navigation.rows) {
		navigation.rows = nil
		navigation.version.Store(0)
		if err := store.RefreshDecideNavigation(ctx, rows); err != nil {
			return err
		}
		navigation.rows = rows
	}
	navigation.version.Store(version)
	return nil
}

func (s *Server) refreshDecideAfterArchive() {
	if s.takkDecideProxy == nil {
		return
	}
	s.goHeraBG(func() {
		if err := s.refreshTakkDecideNavigation(context.Background()); err != nil {
			uxlog.Log("[decide] Takk archive navigation refresh failed: %v", err)
		}
	})
}

func (s *Server) mintTakkDecisionLink(w http.ResponseWriter, r *http.Request, role, focus int64) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	minter, ok := s.board.(interface {
		MintDecideTicket(context.Context, []heramodel.BoardCoordinator, int64, int64) (string, int64, error)
	})
	if !ok || s.takkDecideProxy == nil {
		s.writeTakkDecideUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), board.DecideMintTimeout)
	defer cancel()
	unlock, err := s.takkNavigation.lock(ctx)
	if err != nil {
		writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
		return
	}
	defer unlock()
	s.takkNavigation.version.Store(0)
	s.takkNavigation.rows = nil
	rows, err := s.decisionBoardRows()
	if err != nil {
		uxlog.Log("[decide] Takk ticket navigation failed")
		writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
		return
	}
	if len(rows) == 0 {
		writeCodedErr(w, http.StatusConflict, "no_boards", "No visible boards")
		return
	}
	ticket, boardID, err := minter.MintDecideTicket(ctx, rows, role, focus)
	if errors.Is(err, db.ErrHeraBoardNotFound) {
		writeErr(w, http.StatusBadRequest, "focus is not an item on this board", nil)
		return
	}
	if err != nil {
		uxlog.Log("[decide] Takk ticket failed role=%d boards=%d", role, len(rows))
		writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
		return
	}
	fragment := url.Values{}
	if boardID != 0 {
		fragment.Set("board", strconv.FormatInt(boardID, 10))
	}
	if focus != 0 {
		fragment.Set("item", strconv.FormatInt(focus, 10))
	}
	// Keep the ticket first for the browser handoff. Focus is also in the
	// fragment so an existing tab can switch boards without reloading.
	link := "/decide#ticket=" + url.QueryEscape(ticket)
	if len(fragment) != 0 {
		link += "&" + fragment.Encode()
	}
	uxlog.Log("[decide] Takk ticket minted role=%d boards=%d", role, len(rows))
	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}
