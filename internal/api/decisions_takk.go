package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

var (
	takkItemRoute      = regexp.MustCompile(`^/api/v1/items/[1-9][0-9]*$`)
	takkAttentionRoute = regexp.MustCompile(`^/api/v1/items/[1-9][0-9]*/attention$`)
	takkItemsRoute     = regexp.MustCompile(`^/api/v1/boards/[1-9][0-9]*/items$`)
	takkResponsesRoute = regexp.MustCompile(`^/api/v1/boards/[1-9][0-9]*/responses$`)
)

// SetTakkDecide selects the Takk page before serving HTTP. An empty endpoint
// leaves the page unavailable when no embedded listener is running.
func (s *Server) SetTakkDecide(endpoint string) error {
	s.takkDecide = true
	if endpoint == "" {
		return nil
	}
	target, err := url.Parse(endpoint)
	if err != nil || target.Scheme != "http" || target.Hostname() != "127.0.0.1" ||
		target.Port() == "" || target.User != nil || target.Path != "" ||
		target.RawQuery != "" || target.ForceQuery || target.Fragment != "" {
		return errors.New("embedded loopback endpoint required for Takk Decide")
	}
	s.takkDecideProxy = &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Host = p.In.Host
			p.Out.Header.Del("Authorization")
			p.Out.Header.Del("Cookie")
			if cookie, err := p.In.Cookie("board_review"); err == nil {
				p.Out.AddCookie(cookie)
			}
			p.SetXForwarded()
			// Tailscale Serve terminates HTTPS and connects over loopback.
			// Ignore protocol assertions from direct remote callers.
			if host, _, err := net.SplitHostPort(p.In.RemoteAddr); err == nil &&
				net.ParseIP(host).IsLoopback() && p.In.Header.Get("X-Forwarded-Proto") == "https" {
				p.Out.Header.Set("X-Forwarded-Proto", "https")
			}
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Cache-Control")
			response.Header.Del("Referrer-Policy")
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
		"/decide/style.css", "/decide/local-paths.js", "/decide/local-paths.css":
		return method == http.MethodGet || method == http.MethodHead
	case "/api/v1/boards", "/api/v1/events", "/api/v1/human-sessions/current":
		return method == http.MethodGet
	case "/api/v1/human-sessions":
		return method == http.MethodPost
	}
	switch method {
	case http.MethodGet:
		return takkItemsRoute.MatchString(path) || takkItemRoute.MatchString(path)
	case http.MethodPatch:
		return takkAttentionRoute.MatchString(path)
	case http.MethodPost:
		return takkResponsesRoute.MatchString(path)
	}
	return false
}

func (s *Server) takkDecideMiddleware(next http.Handler) http.Handler {
	if !s.takkDecide {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case path == "/decide", strings.HasPrefix(path, "/decide/"),
			path == "/api/v1", strings.HasPrefix(path, "/api/v1/"),
			path == "/api/hera/board/decision-session", path == "/api/hera/board/decision-events":
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			if r.URL.EscapedPath() != path || !takkDecideRoute(r.Method, path) {
				http.NotFound(w, r)
				return
			}
			if s.takkDecideProxy == nil {
				writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
				return
			}
			s.takkDecideProxy.ServeHTTP(w, r)
		default:
			next.ServeHTTP(w, r)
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
		writeCodedErr(w, http.StatusServiceUnavailable, "board_unavailable", "Board unavailable")
		return
	}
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
	ticket, boardID, err := minter.MintDecideTicket(r.Context(), rows, role, focus)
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
