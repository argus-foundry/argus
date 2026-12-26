package api

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"
)

const (
	localFileSessionPath   = LocalFilesBaseURL + "/session"
	localFileAppCookie     = "argus_file_viewer"
	localFileDecideCookie  = "argus_decide_file_viewer"
	localFileSessionMaxAge = 15 * time.Minute
)

type localFileSession struct {
	tokenHash string // empty for the master credential, which lives with this Server
	expires   time.Time
}

type localFileSessions struct {
	mu       sync.Mutex
	sessions map[string]localFileSession
}

func (s *Server) localFileMiddleware(routes, authenticated http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localFileRoute(r.URL.Path) {
			authenticated.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if r.URL.Query().Has("token") {
			writeLocalFileError(w, r, http.StatusUnauthorized, "use a Bearer header or viewer session")
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
			writeLocalFileError(w, r, http.StatusForbidden, "viewer requires same-origin access")
			return
		}
		if r.URL.Path == localFileSessionPath {
			switch r.Method {
			case http.MethodPost:
				authenticated.ServeHTTP(w, r)
			case http.MethodDelete:
				s.clearLocalFileSession(w, r)
			default:
				w.Header().Set("Allow", "POST, DELETE")
				writeLocalFileError(w, r, http.StatusMethodNotAllowed, "viewer session requires POST or DELETE")
			}
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeLocalFileError(w, r, http.StatusMethodNotAllowed, "file access is read-only")
			return
		}
		if r.Header.Get("Authorization") != "" {
			authenticated.ServeHTTP(w, r)
			return
		}
		if cookie, err := r.Cookie(localFileAppCookie); err == nil && s.validLocalFileSession(cookie.Value) {
			routes.ServeHTTP(w, r)
			return
		}
		if cookie, err := r.Cookie(localFileDecideCookie); err == nil {
			switch s.localFileDecideSession(r, cookie.Value) {
			case http.StatusOK:
				routes.ServeHTTP(w, r)
			case http.StatusForbidden:
				writeLocalFileError(w, r, http.StatusForbidden, "Decide session requires same-origin file access")
			default:
				writeLocalFileError(w, r, http.StatusUnauthorized, "Decide session could not be verified")
			}
			return
		}
		authenticated.ServeHTTP(w, r)
	})
}

func (s *Server) handleLocalFileSession(w http.ResponseWriter, r *http.Request) {
	value, err := GenerateToken()
	if err != nil {
		writeLocalFileError(w, r, http.StatusInternalServerError, "could not create viewer session")
		return
	}
	var tokenHash string
	if authOrigin(r) != "master" {
		tokenHash = hashToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	now := time.Now()
	expires := now.Add(localFileSessionMaxAge)
	s.localFileSessions.mu.Lock()
	if s.localFileSessions.sessions == nil {
		s.localFileSessions.sessions = make(map[string]localFileSession)
	}
	for id, session := range s.localFileSessions.sessions {
		if !now.Before(session.expires) {
			delete(s.localFileSessions.sessions, id)
		}
	}
	if previous, err := r.Cookie(localFileAppCookie); err == nil {
		delete(s.localFileSessions.sessions, previous.Value)
	}
	s.localFileSessions.sessions[value] = localFileSession{tokenHash: tokenHash, expires: expires}
	s.localFileSessions.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: localFileAppCookie, Value: value, Path: LocalFilesBaseURL, Expires: expires,
		MaxAge: int(localFileSessionMaxAge.Seconds()), HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: localFileHTTPS(r),
	})
	uxlog.Log("[local-files] POST viewer session allowed from=%s", authOrigin(r))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) clearLocalFileSession(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(localFileAppCookie); err == nil {
		s.localFileSessions.mu.Lock()
		delete(s.localFileSessions.sessions, cookie.Value)
		s.localFileSessions.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name: localFileAppCookie, Path: LocalFilesBaseURL, MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: localFileHTTPS(r),
	})
	uxlog.Log("[local-files] DELETE viewer session allowed")
	w.WriteHeader(http.StatusNoContent)
}

func localFileHTTPS(r *http.Request) bool {
	return r.TLS != nil || (remoteIsLoopback(r) && r.Header.Get("X-Forwarded-Proto") == "https")
}

func (s *Server) validLocalFileSession(id string) bool {
	s.localFileSessions.mu.Lock()
	session, exists := s.localFileSessions.sessions[id]
	s.localFileSessions.mu.Unlock()
	if !exists || !time.Now().Before(session.expires) {
		return false
	}
	if session.tokenHash == "" {
		return true
	}
	token, err := s.db.FindAPITokenByHash(session.tokenHash)
	return err == nil && token != nil
}

// Scope an alias of Takk's existing grant to the viewer. Reusing the grant
// preserves the upstream expiry and revocation without another session store.
func setDecideLocalFileCookie(response *http.Response) {
	if response.Request.Method != http.MethodPost || response.Request.URL.Path != "/api/v1/human-sessions" ||
		response.StatusCode != http.StatusCreated {
		return
	}
	for _, cookie := range response.Cookies() {
		if cookie.Name == "board_review" {
			cookie.Name = localFileDecideCookie
			cookie.Path = LocalFilesBaseURL
			cookie.Domain = ""
			cookie.HttpOnly = true
			cookie.SameSite = http.SameSiteStrictMode
			response.Header.Add("Set-Cookie", cookie.String())
			return
		}
	}
}

func (s *Server) localFileDecideSession(r *http.Request, value string) int {
	proxy := s.takkDecideProxy
	if s.boardDisabled || proxy == nil {
		return http.StatusUnauthorized
	}
	ctx, cancel := context.WithTimeout(r.Context(), takkDecideSyncTimeout)
	defer cancel()
	check := r.Clone(ctx)
	check.Method = http.MethodGet
	check.URL = &url.URL{Path: takkCurrentSession}
	check.RequestURI = ""
	check.Body = nil
	check.ContentLength = 0
	check.Header.Del("Cookie")
	check.AddCookie(&http.Cookie{Name: "board_review", Value: value})
	// Reuse the proxy's header selection and origin forwarding. Takk verifies
	// expiry, revocation and the origin of the replayed review grant.
	forward := check.Clone(ctx)
	forward.Header = make(http.Header)
	forward.Header.Set("Origin", check.Header.Get("Origin"))
	proxy.Rewrite(&httputil.ProxyRequest{In: check, Out: forward})
	response, err := proxy.Transport.RoundTrip(forward)
	if err != nil {
		uxlog.Log("[local-files] Decide session verification request failed: %v", err)
		return http.StatusUnauthorized
	}
	_ = response.Body.Close()
	return response.StatusCode
}
