package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

type decideNavigationFixture struct{ board.Store }

func (decideNavigationFixture) RefreshDecideNavigation(context.Context, []heramodel.BoardCoordinator) error {
	return nil
}

func TestTakkDecideProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.Header.Get("Authorization"), "")
		testutil.Equal(t, r.Host, "argus.example:7743")
		testutil.Equal(t, r.Header.Get("X-Forwarded-Host"), r.Host)
		testutil.Equal(t, r.Header.Get("X-Forwarded-Proto"), "http")
		testutil.DeepEqual(t, r.Header.Values("Cookie"), []string{"board_review=review-cookie"})
		w.Header().Set("Cache-Control", "public")
		if r.URL.Path == "/api/v1/items/500" {
			http.Error(w, "Takk is unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	s, database := testServer(t)
	s.SetBoardStore(decideNavigationFixture{board.Unavailable(database, board.ErrBoardUnavailable)})
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	handler := s.takkDecideMiddleware(fallback)
	type routeCase struct {
		method, path string
		status       int
	}
	cases := []routeCase{
		{"GET", "/api/v1/boards/1/items?kind=decision&include_closed=true", 204},
		{"GET", "/api/v1/items/2", 204},
		{"GET", "/api/v1/items/2/change", 204},
		{"PATCH", "/api/v1/items/2", 204},
		{"PATCH", "/api/v1/items/2/change", 404},
		{"POST", "/api/v1/boards/1/items/2/reply-attachments/image", 404},
		{"PUT", "/api/v1/boards/1/items/2/reply-attachments/image/extra", 404},
		{"GET", "/api/v1/items/500", 503},
		{"PATCH", "/api/v1/items/2/attention", 204},
		{"DELETE", "/api/v1/items/2/attention", 404},
		{"POST", "/api/v1/boards/1/responses", 204},
		{"GET", "/api/v1/events?board_id=1", 204},
		{"POST", "/api/v1/events", 404},
		{"POST", "/api/v1/human-sessions", 204},
		{"GET", "/api/v1/human-sessions/current", 204},
		{"POST", "/api/v1/human-sessions/current", 404},
		{"GET", "/api/v1/boards", 204},
		{"GET", "/api/v1/search?q=%2312&limit=20", 204},
		{"POST", "/api/v1/search", 404},
		{"GET", "/api/v1/search/extra", 404},
		{"GET", "/decide/anything.js", 404},
		{"POST", "/api/v1/boards", 404},
		{"POST", "/api/v1/human-tickets", 404},
		{"GET", "/api/v1/boards/1/settings", 404},
		{"GET", "/settings", 204},
		{"HEAD", "/settings", 204},
		{"POST", "/settings", 404},
		{"GET", "/settings/", 404},
		{"GET", "/settings/other.js", 404},
		{"GET", "/settings/%2e%2e/decide", 404},
		{"GET", "/api/v1/settings", 204},
		{"PATCH", "/api/v1/settings", 204},
		{"PUT", "/api/v1/settings", 404},
		{"POST", "/api/v1/settings", 404},
		{"DELETE", "/api/v1/settings", 404},
		{"GET", "/api/v1/settings/kinds", 204},
		{"POST", "/api/v1/settings/kinds", 204},
		{"DELETE", "/api/v1/settings/kinds", 404},
		{"PATCH", "/api/v1/settings/kinds/fyi", 204},
		{"DELETE", "/api/v1/settings/kinds/local/review", 204},
		{"GET", "/api/v1/settings/kinds/fyi", 404},
		{"DELETE", "/api/v1/settings/kinds/../themes/x", 404},
		{"DELETE", "/api/v1/settings/themes/custom", 404},
		{"GET", "/api/v1/settings/themes/custom", 404},
		{"DELETE", "/api/v1/items/2", 404},
		{"GET", "/api/v1/boards/01/items", 404},
		{"GET", "/api/v1/boards/%31/items", 404},
		{"GET", "/api/hera/board/decision-events", 404},
		{"POST", "/api/hera/board/decision-session", 404},
		{"GET", "/api/hera/roles/1/board/decide-items", 418},
		{"POST", "/api/hera/roles/1/board/answers", 418},
		{"GET", "/api/tasks", 418},
	}
	for _, path := range []string{
		"/decide", "/decide/", "/decide/app.js", "/decide/markup.js", "/decide/transport.js",
		"/decide/style.css", "/decide/local-paths.js", "/decide/local-paths.css",
		"/decide/theme.js", "/decide/themes.css", "/decide/custom-themes.css", "/decide/changes.js",
		"/settings/settings.js", "/settings/settings.css", "/settings/settings-kinds.js",
	} {
		cases = append(cases, routeCase{"GET", path, 204}, routeCase{"HEAD", path, 204}, routeCase{"POST", path, 404})
	}
	for _, method := range []string{"GET", "HEAD", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT"} {
		cases = append(cases, routeCase{method, "/api/v1/human-sessions", 404})
	}
	for _, test := range cases {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://argus.example:7743"+test.path, nil)
			req.Method = test.method
			req.Header.Set("Authorization", "Bearer test-token")
			req.Header.Set("X-Forwarded-Host", "wrong.example")
			req.Header.Set("X-Forwarded-Proto", "https")
			req.AddCookie(&http.Cookie{Name: "argus_session", Value: "argus-cookie"})
			req.AddCookie(&http.Cookie{Name: "browser_preferences", Value: "another-cookie"})
			req.AddCookie(&http.Cookie{Name: "board_review", Value: "review-cookie"})
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			testutil.Equal(t, w.Code, test.status)
			if test.status != 418 {
				testutil.DeepEqual(t, w.Header().Values("Cache-Control"), []string{"no-store"})
				testutil.Equal(t, w.Header().Get("Referrer-Policy"), "no-referrer")
			}
			if test.status == http.StatusServiceUnavailable {
				testutil.Contains(t, w.Body.String(), "Takk is unavailable")
			}
		})
	}
}

func TestTakkDecideReplyUpload(t *testing.T) {
	const path = "/api/v1/boards/1/items/2/reply-attachments/image_1"
	const origin = "http://argus.example:7743"
	const mib = 1 << 20
	const upstreamLimitMessage = "Image uploads are limited to 25 MiB."
	var forwarded atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		testutil.Equal(t, r.Method, http.MethodPut)
		testutil.Equal(t, r.URL.Path, path)
		testutil.Equal(t, r.Header.Get("Origin"), origin)
		testutil.Equal(t, r.Header.Get("X-CSRF-Token"), "csrf-token")
		testutil.Equal(t, r.Header.Get("X-Expected-Revision"), "4")
		testutil.Equal(t, r.Header.Get("Content-Type"), "image/png")
		testutil.Equal(t, r.Header.Get("Authorization"), "")
		testutil.Equal(t, r.Header.Get("Cookie"), "board_review=review-cookie")
		body, err := io.ReadAll(r.Body)
		testutil.NoError(t, err)
		testutil.Equal(t, bytes.Count(body, []byte{'x'}), len(body))
		w.Header().Set("X-Test-Upload-Size", strconv.Itoa(len(body)))
		if len(body) > 25*mib {
			http.Error(w, upstreamLimitMessage, http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)

	s, database := testServer(t)
	s.SetBoardStore(decideNavigationFixture{board.Unavailable(database, board.ErrBoardUnavailable)})
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	handler := s.httpHandler()
	for _, tc := range []struct {
		name      string
		size      int
		streamed  bool
		status    int
		forwarded bool
		message   string
	}{
		{"12 MiB reaches Takk", 12 * mib, false, http.StatusNoContent, true, ""},
		{"12 MiB streams to Takk", 12 * mib, true, http.StatusNoContent, true, ""},
		{"26 MiB reaches Takk and returns its error", 26 * mib, false, http.StatusRequestEntityTooLarge, true, upstreamLimitMessage},
		{"over proxy limit", 26*mib + 1, false, http.StatusRequestEntityTooLarge, false, "Image upload exceeds 26 MiB"},
		{"over proxy limit without content length", 26*mib + 1, true, http.StatusRequestEntityTooLarge, false, "Image upload exceeds 26 MiB"},
		{"unreadable body", 0, true, http.StatusBadRequest, false, "Could not read image upload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(strings.Repeat("x", tc.size))
			switch {
			case tc.size == 0:
				body = iotest.ErrReader(io.ErrUnexpectedEOF)
			case tc.streamed:
				body = io.LimitReader(body, int64(tc.size))
			}
			req := httptest.NewRequest(http.MethodPut, origin+path, body)
			if tc.streamed {
				req.ContentLength = -1
			}
			req.Header.Set("Origin", origin)
			req.Header.Set("X-CSRF-Token", "csrf-token")
			req.Header.Set("X-Expected-Revision", "4")
			req.Header.Set("Content-Type", "image/png")
			req.Header.Set("Authorization", "Bearer test-token")
			req.Header.Set("Cookie", "board_review=review-cookie; unrelated=do-not-forward")
			w := httptest.NewRecorder()
			before := forwarded.Load()
			handler.ServeHTTP(w, req)
			testutil.Equal(t, w.Code, tc.status)
			if tc.forwarded {
				testutil.Equal(t, forwarded.Load(), before+1)
				testutil.Equal(t, w.Header().Get("X-Test-Upload-Size"), strconv.Itoa(tc.size))
			} else {
				testutil.Equal(t, forwarded.Load(), before)
			}
			if tc.message != "" {
				testutil.Contains(t, w.Body.String(), tc.message)
			}
		})
	}
}

func TestTakkDecideReceiptAttachment(t *testing.T) {
	const path = "/api/v1/boards/1/receipts/argus-human/reply_1/attachments/image-1"
	image := []byte("image response")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.URL.Path, path)
		testutil.Equal(t, r.Header.Get("Authorization"), "")
		if r.Header.Get("Cookie") != "board_review=review-cookie" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(image)
	}))
	t.Cleanup(upstream.Close)

	s, database := testServer(t)
	s.SetBoardStore(decideNavigationFixture{board.Unavailable(database, board.ErrBoardUnavailable)})
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	handler := s.httpHandler()
	for _, tc := range []struct {
		name, method, path, cookie string
		status                     int
	}{
		{"session", http.MethodGet, path, "board_review=review-cookie; unrelated=do-not-forward", http.StatusOK},
		{"bearer only", http.MethodGet, path, "", http.StatusUnauthorized},
		{"wrong method", http.MethodPost, path, "", http.StatusNotFound},
		{"escaped ID", http.MethodGet, strings.Replace(path, "image-1", "image%2d1", 1), "", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://argus.example:7743"+tc.path, nil)
			req.Header.Set("Authorization", "Bearer test-token")
			req.Header.Set("Cookie", tc.cookie)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			testutil.Equal(t, w.Code, tc.status)
			if tc.status == http.StatusOK {
				testutil.True(t, bytes.Equal(w.Body.Bytes(), image))
				testutil.Equal(t, w.Header().Get("Content-Type"), "image/png")
				testutil.Equal(t, w.Header().Get("X-Content-Type-Options"), "nosniff")
				testutil.Equal(t, w.Header().Get("Cache-Control"), "no-store")
			}
		})
	}
}

func TestTakkDecideSearch(t *testing.T) {
	const query = "q=%2312+deploy&limit=20"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testutil.Equal(t, r.URL.Path, "/api/v1/search")
		testutil.Equal(t, r.URL.RawQuery, query)
		testutil.Equal(t, r.Header.Get("Authorization"), "")
		if r.Header.Get("Cookie") != "board_review=review-cookie" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	t.Cleanup(upstream.Close)

	s, database := testServer(t)
	s.SetBoardStore(decideNavigationFixture{board.Unavailable(database, board.ErrBoardUnavailable)})
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	handler := s.httpHandler()
	for _, tc := range []struct {
		name, method, cookie string
		status               int
	}{
		{"session keeps query", http.MethodGet, "board_review=review-cookie", http.StatusOK},
		{"bearer only is rejected", http.MethodGet, "", http.StatusUnauthorized},
		{"wrong method", http.MethodPost, "board_review=review-cookie", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://argus.example:7743/api/v1/search?"+query, nil)
			req.Header.Set("Authorization", "Bearer test-token")
			req.Header.Set("Cookie", tc.cookie)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			testutil.Equal(t, w.Code, tc.status)
			testutil.Equal(t, w.Header().Get("Cache-Control"), "no-store")
		})
	}
}

func TestTakkDecideRevokesArchivedBoard(t *testing.T) {
	s, database := testServer(t)
	const origin = "http://127.0.0.1:7743"
	store, upstream := boardtest.Takk(t, database, origin)
	s.SetBoardStore(store)
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	makeDecision := func(name string) *db.HeraBoardItem {
		t.Helper()
		orch, err := database.CreateHeraOrchestrator(name, "")
		testutil.NoError(t, err)
		role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
			OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
		})
		testutil.NoError(t, err)
		item, err := store.PostHeraBoardItem(role.ID, "decision", "Ship the release", "Context", &db.HeraBoardStructure{
			Options: []db.HeraBoardOption{
				{ID: "ship", Label: "Ship"},
				{ID: "wait", Label: "Wait"},
			},
		})
		testutil.NoError(t, err)
		return item
	}
	archived, visible := makeDecision("Archive this"), makeDecision("Keep this")
	handler := s.httpHandler()
	var cookie *http.Cookie
	var session client.HumanSession
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Authorization", "Bearer test-token")
		if cookie != nil {
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", session.CSRF)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	w := call("POST", "/api/hera/board/decision-link", "{}")
	testutil.Equal(t, w.Code, http.StatusOK)
	var link struct{ URL string }
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &link))
	target, err := url.Parse(link.URL)
	testutil.NoError(t, err)
	launch, err := url.ParseQuery(target.Fragment)
	testutil.NoError(t, err)
	w = call("POST", "/api/v1/human-sessions", fmt.Sprintf(`{"ticket":%q}`, launch.Get("ticket")))
	testutil.Equal(t, w.Code, http.StatusCreated)
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &session))
	cookie = w.Result().Cookies()[0]
	read := func(id int64) *httptest.ResponseRecorder {
		return call("GET", fmt.Sprintf("/api/v1/items/%d", id), "")
	}
	loadItem := func(id int64) client.Item {
		t.Helper()
		w := read(id)
		testutil.Equal(t, w.Code, http.StatusOK)
		var item client.Item
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &item))
		return item
	}
	hiddenItem, visibleItem := loadItem(archived.ID), loadItem(visible.ID)
	answer := func(item client.Item) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(client.ResponsesRequest{Actions: []client.Response{
			{ActionID: fmt.Sprintf("answer-%d", item.ID), ItemID: item.ID, ExpectedRevision: item.Revision, Action: "answer", Choice: "ship"},
		}})
		testutil.NoError(t, err)
		return call("POST", fmt.Sprintf("/api/v1/boards/%d/responses", item.BoardID), string(body))
	}
	t.Run("archived board", func(t *testing.T) {
		testutil.NoError(t, database.ArchiveHeraRole(archived.RoleID))
		testutil.Equal(t, read(archived.ID).Code, http.StatusNotFound)
		w := call("GET", "/api/v1/boards", "")
		testutil.Equal(t, w.Code, http.StatusOK)
		testutil.False(t, strings.Contains(w.Body.String(), "Archive this"))
		testutil.NoError(t, database.UnarchiveHeraRole(archived.RoleID))
		testutil.Equal(t, read(archived.ID).Code, http.StatusOK)
		testutil.NoError(t, database.ArchiveHeraRole(archived.RoleID))
		testutil.Equal(t, answer(hiddenItem).Code, http.StatusForbidden)
	})
	t.Run("visible sibling", func(t *testing.T) {
		testutil.Equal(t, read(visible.ID).Code, http.StatusOK)
		w := answer(visibleItem)
		testutil.Equal(t, w.Code, http.StatusOK)
		var result client.ResponsesResult
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		testutil.Equal(t, len(result.Results), 1)
		testutil.True(t, result.Results[0].Receipt != nil)
	})
	t.Run("reviewer redaction", func(t *testing.T) {
		item, err := store.PostHeraBoardItem(visible.RoleID, "fyi", "Review note", "Former draft")
		testutil.NoError(t, err)
		testutil.NoError(t, store.ReadHeraBoardItem(item.RoleID, item.ID))
		_, err = store.UpdateHeraBoardItemWithMetadata(item.RoleID, item.ID, item.Kind, item.Subject, "Current text",
			db.HeraBoardMetadataPatch{ChangeNote: "Revised the draft"})
		testutil.NoError(t, err)
		current := loadItem(item.ID)
		testutil.True(t, current.ChangeAfterRead)
		path := fmt.Sprintf("/api/v1/items/%d", item.ID)
		change := call("GET", path+"/change", "")
		testutil.Equal(t, change.Code, http.StatusOK)
		testutil.Contains(t, change.Body.String(), "Former draft")
		testutil.Contains(t, change.Body.String(), "Revised the draft")
		body := fmt.Sprintf(`{"expected_revision":%d,"redact_previous":true}`, current.Revision)
		csrf := session.CSRF
		session.CSRF = "invalid"
		testutil.Equal(t, call("PATCH", path, body).Code, http.StatusForbidden)
		session.CSRF = csrf
		testutil.Equal(t, call("PATCH", path, fmt.Sprintf(`{"expected_revision":%d,"body":"Browser edit","redact_previous":true}`, current.Revision)).Code, http.StatusForbidden)
		testutil.Equal(t, call("PATCH", path, body).Code, http.StatusOK)
		after := loadItem(item.ID)
		testutil.Equal(t, after.Revision, current.Revision)
		testutil.Equal(t, after.Body, current.Body)
		change = call("GET", path+"/change", "")
		testutil.Equal(t, change.Code, http.StatusOK)
		testutil.Contains(t, change.Body.String(), `"redacted":true`)
		testutil.False(t, strings.Contains(change.Body.String(), "Former draft"))
		testutil.NoError(t, database.ArchiveHeraRole(item.RoleID))
		testutil.Equal(t, call("GET", path+"/change", "").Code, http.StatusNotFound)
		refused := call("PATCH", path, body)
		testutil.True(t, refused.Code == http.StatusForbidden || refused.Code == http.StatusNotFound)
	})
}

func TestTakkDecideProxyUnavailable(t *testing.T) {
	s, _ := testServer(t)
	testutil.Error(t, s.SetTakkDecide("http://remote.example:7745"))
	r := httptest.NewRequest("GET", "/decide", nil)
	w := httptest.NewRecorder()
	s.takkDecideMiddleware(nil).ServeHTTP(w, r)
	testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
	testutil.Equal(t, codeOf(t, w), "decide_loopback_required")
	testutil.Contains(t, w.Body.String(), "Decide requires a loopback Takk server")
	w = httptest.NewRecorder()
	s.httpHandler().ServeHTTP(w, authedReq("POST", "/api/hera/board/decision-link", "{}"))
	testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
	testutil.Contains(t, w.Body.String(), "Decide requires a loopback Takk server")

	upstream := httptest.NewServer(http.NewServeMux())
	upstream.Close()
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	w = httptest.NewRecorder()
	s.takkDecideMiddleware(nil).ServeHTTP(w, r)
	testutil.Equal(t, w.Code, http.StatusBadGateway)
	testutil.Contains(t, w.Body.String(), "board_unavailable")
	testutil.NoError(t, s.SetTakkDecide(""))
}

func TestTakkDecideExternalLoopback(t *testing.T) {
	for _, tc := range []struct{ host, network, listen string }{
		{"127.0.0.1", "tcp4", "127.0.0.1:0"},
		{"localhost", "tcp4", "127.0.0.1:0"},
		{"::1", "tcp6", "[::1]:0"},
	} {
		t.Run(tc.host, func(t *testing.T) {
			listener, err := net.Listen(tc.network, tc.listen)
			if err != nil && tc.network == "tcp6" {
				t.Skipf("no IPv6 loopback: %v", err)
			}
			testutil.NoError(t, err)
			upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				testutil.Equal(t, r.Host, "argus.tail.ts.net:7743")
				testutil.Equal(t, r.Header.Get("Authorization"), "")
				w.WriteHeader(http.StatusNoContent)
			}))
			_ = upstream.Listener.Close()
			upstream.Listener = listener
			upstream.Start()
			defer upstream.Close()
			endpoint := "http://" + net.JoinHostPort(tc.host, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
			s := &Server{}
			testutil.NoError(t, s.SetTakkDecide(endpoint))
			req := httptest.NewRequest("GET", "http://argus.tail.ts.net:7743/decide", nil)
			req.Header.Set("Authorization", "Bearer test-token")
			w := httptest.NewRecorder()
			s.takkDecideMiddleware(http.NotFoundHandler()).ServeHTTP(w, req)
			testutil.Equal(t, w.Code, http.StatusNoContent)
		})
	}
}

func TestTakkDecisionLinkWithoutBoards(t *testing.T) {
	s, database := testServer(t)
	store, upstream := boardtest.Takk(t, database)
	testutil.NoError(t, s.SetTakkDecide(""))
	handler := s.httpHandler()
	req := func() *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, authedReq("POST", "/api/hera/board/decision-link", "{}"))
		return w
	}
	w := req()
	testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
	testutil.Equal(t, codeOf(t, w), "board_unavailable")
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	s.SetBoardStore(store)
	w = req()
	testutil.Equal(t, w.Code, http.StatusConflict)
	testutil.Equal(t, codeOf(t, w), "no_boards")
}

func TestTakkDecisionLinkRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, database := testServer(t)
	file := filepath.Join(home, "file.txt")
	testutil.NoError(t, os.WriteFile(file, []byte("shared file"), 0o600))
	testutil.NoError(t, database.Add(&model.Task{ID: "viewer", Name: "Viewer", Worktree: home}))
	const host = "argus.tail.ts.net"
	const origin = "https://" + host
	store, upstream := boardtest.Takk(t, database, takkDecideOrigins(7743, net.ParseIP("100.65.0.2"), host)...)
	s.SetBoardStore(store)
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))

	addRole := func(name string) int64 {
		t.Helper()
		orch, err := database.CreateHeraOrchestrator(name, "")
		testutil.NoError(t, err)
		role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
			OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
		})
		testutil.NoError(t, err)
		return role.ID
	}
	first, second, hidden := addRole("First"), addRole("Second"), addRole("Hidden")
	nested := addRole("Nested")
	parent, err := database.HeraRole(first)
	testutil.NoError(t, err)
	child, err := database.HeraRole(nested)
	testutil.NoError(t, err)
	testutil.NoError(t, database.CreateHeraOrchLink(parent.OrchestratorID, child.OrchestratorID, first))
	nestedItem, err := store.PostHeraBoardItem(nested, "fyi", "Nested notice", "Context")
	testutil.NoError(t, err)
	focus, err := store.PostHeraBoardItem(first, "fyi", "Finished", "Context")
	testutil.NoError(t, err)
	_, _, err = store.DismissHeraBoardItem(first, focus.ID, focus.UpdatedAt, "Reviewed")
	testutil.NoError(t, err)
	other, err := store.PostHeraBoardItem(second, "fyi", "Visible", "Context")
	testutil.NoError(t, err)
	secret, err := store.PostHeraBoardItem(hidden, "fyi", "Hidden item", "Context")
	testutil.NoError(t, err)
	testutil.NoError(t, database.ArchiveHeraRole(hidden))

	handler := s.httpHandler()
	call := func(method, path, body, originHeader, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Origin", originHeader)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	testutil.Equal(t, call("GET", "/api/v1/boards", "", "", "test-token", nil).Code, 401)
	testutil.Equal(t, call("POST", "/api/hera/board/decision-link", "{}", "", "", nil).Code, 401)
	testutil.Equal(t, call("GET", "/decide", "", "", "", nil).Code, 200)
	wrongBoard := fmt.Sprintf("/api/hera/roles/%d/board/decision-link", second)
	wrongFocus := fmt.Sprintf(`{"focus_item_id":%d}`, focus.ID)
	testutil.Equal(t, call("POST", wrongBoard, wrongFocus, "", "test-token", nil).Code, 400)
	for _, tc := range []struct {
		name, path, requestBody string
		focus                   int64
	}{
		{"aggregate", "/api/hera/board/decision-link", "{}", 0},
		{"focused", fmt.Sprintf("/api/hera/roles/%d/board/decision-link", first), fmt.Sprintf(`{"focus_item_id":%d}`, focus.ID), focus.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := call("POST", tc.path, tc.requestBody, "", "test-token", nil)
			testutil.Equal(t, w.Code, 200)
			var link struct{ URL string }
			testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &link))
			testutil.True(t, strings.HasPrefix(link.URL, "/decide#ticket="))
			target, err := url.Parse(link.URL)
			testutil.NoError(t, err)
			fragment, err := url.ParseQuery(target.Fragment)
			testutil.NoError(t, err)
			if tc.focus != 0 {
				testutil.Equal(t, fragment.Get("item"), strconv.FormatInt(focus.ID, 10))
			}
			body := fmt.Sprintf(`{"ticket":%q}`, fragment.Get("ticket"))
			testutil.Equal(t, call("POST", "/api/v1/human-sessions", body, "https://untrusted.example", "", nil).Code, 403)
			w = call("POST", "/api/v1/human-sessions", body, origin, "", nil)
			testutil.Equal(t, w.Code, 201)
			testutil.Contains(t, w.Body.String(), `"principal_id":"argus-human"`)
			testutil.Contains(t, w.Body.String(), `"return_link":{"url":"/","label":"Back to Argus"}`)
			cookies := w.Result().Cookies()
			testutil.Equal(t, len(cookies), 2)
			cookie := cookies[0]
			testutil.True(t, cookie.Secure && cookie.HttpOnly)
			fileCookie := cookies[1]
			testutil.Equal(t, fileCookie.Name, localFileDecideCookie)
			testutil.Equal(t, fileCookie.Path, LocalFilesBaseURL)
			testutil.Equal(t, fileCookie.SameSite, http.SameSiteStrictMode)
			testutil.True(t, fileCookie.Secure && fileCookie.HttpOnly)
			testutil.Equal(t, fileCookie.Expires, cookie.Expires)
			testutil.Equal(t, fileCookie.MaxAge, cookie.MaxAge)
			testutil.Equal(t, call("POST", "/api/v1/human-sessions", body, origin, "", nil).Code, 401)
			w = call("GET", "/api/v1/boards", "", "", "", cookie)
			testutil.Equal(t, w.Code, 200)
			testutil.Contains(t, w.Body.String(), `"title":"First"`)
			testutil.Contains(t, w.Body.String(), `"title":"Second"`)
			testutil.False(t, strings.Contains(w.Body.String(), "Hidden"))
			var roster client.BoardList
			testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &roster))
			var parentID, nestedParentID int64
			for _, board := range roster.Boards {
				switch board.Title {
				case "First":
					parentID = board.ID
				case "Nested":
					nestedParentID = board.ParentBoardID
				}
			}
			testutil.True(t, parentID > 0)
			testutil.Equal(t, nestedParentID, parentID)
			testutil.Equal(t, call("GET", fmt.Sprintf("/api/v1/items/%d", nestedItem.ID), "", "", "", cookie).Code, 200)
			testutil.Equal(t, call("GET", fmt.Sprintf("/api/v1/items/%d", other.ID), "", "", "", cookie).Code, 200)
			w = call("GET", fmt.Sprintf("/api/v1/items/%d", secret.ID), "", "", "", cookie)
			testutil.True(t, w.Code == 403 || w.Code == 404)
			testutil.Equal(t, call("GET", "/api/tasks", "", "", "", cookie).Code, 401)
			localPath := "/api/local-files/raw?path=" + url.QueryEscape(file)
			testutil.Equal(t, call("GET", localPath, "", "", "", cookie).Code, 401)
			w = call("GET", localPath, "", "", "", fileCookie)
			testutil.Equal(t, w.Code, 200)
			testutil.Equal(t, w.Body.String(), "shared file")
			testutil.Equal(t, call("GET", "/api/tasks", "", "", "", fileCookie).Code, 401)
			testutil.Equal(t, call("GET", localPath, "", "https://untrusted.example", "", fileCookie).Code, 403)
			expired := *fileCookie
			expired.Value = "invalid"
			testutil.Equal(t, call("GET", localPath, "", "", "", &expired).Code, 401)
		})
	}
	upstream.Close()
	w := call("POST", "/api/hera/board/decision-link", "{}", "", "test-token", nil)
	testutil.Equal(t, w.Code, http.StatusServiceUnavailable)
	testutil.Equal(t, codeOf(t, w), "board_unavailable")
}

var (
	decidePageAsset   = regexp.MustCompile(`(?:src|href)="(/decide/[^"]+)"`)
	settingsPageAsset = regexp.MustCompile(`(?:src|href)="(/settings/[^"]+)"`)
)

// TestTakkDecidePageLoadsThroughProxy loads the real embedded Takk page through
// the Argus proxy and fetches every asset it references, so a Takk bump that
// adds a page asset fails here instead of 404ing in the browser.
func TestTakkDecidePageLoadsThroughProxy(t *testing.T) {
	s, database := testServer(t)
	store, upstream := boardtest.Takk(t, database)
	s.SetBoardStore(decideNavigationFixture{store})
	testutil.NoError(t, s.SetTakkDecide(upstream.URL))
	handler := s.takkDecideMiddleware(http.NotFoundHandler())
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "http://argus.example:7743"+path, nil))
		return w
	}

	page := get(http.MethodGet, "/decide")
	testutil.Equal(t, page.Code, http.StatusOK)
	testutil.Contains(t, page.Header().Get("Content-Security-Policy"), "img-src 'self' blob:")
	testutil.Contains(t, page.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'")
	testutil.False(t, strings.EqualFold(page.Header().Get("X-Frame-Options"), "DENY"))
	testutil.Contains(t, page.Body.String(), `data-theme="prism"`)
	assets := map[string]bool{}
	for _, m := range decidePageAsset.FindAllStringSubmatch(page.Body.String(), -1) {
		assets[m[1]] = true
	}
	for _, want := range []string{"/decide/theme.js", "/decide/themes.css", "/decide/custom-themes.css", "/decide/changes.js"} {
		testutil.Equal(t, assets[want], true)
	}
	testutil.Equal(t, len(assets) >= 6, true)
	for path := range assets {
		t.Run(path, func(t *testing.T) {
			w := get(http.MethodGet, path)
			testutil.Equal(t, w.Code, http.StatusOK)
			testutil.Equal(t, w.Body.Len() > 0 || path == "/decide/custom-themes.css", true)
			testutil.Equal(t, get(http.MethodHead, path).Code, http.StatusOK)
			testutil.Equal(t, get(http.MethodPost, path).Code, http.StatusNotFound)
		})
	}
	// Takk's own Settings page opens through the proxy with every asset it loads.
	testutil.Contains(t, page.Body.String(), `id="settings-link"`)
	settings := get(http.MethodGet, "/settings")
	testutil.Equal(t, settings.Code, http.StatusOK)
	settingsAssets := map[string]bool{}
	for _, m := range decidePageAsset.FindAllStringSubmatch(settings.Body.String(), -1) {
		settingsAssets[m[1]] = true
	}
	for _, m := range settingsPageAsset.FindAllStringSubmatch(settings.Body.String(), -1) {
		settingsAssets[m[1]] = true
	}
	for _, want := range []string{"/settings/settings.js", "/settings/settings.css", "/decide/transport.js"} {
		testutil.Equal(t, settingsAssets[want], true)
	}
	for path := range settingsAssets {
		testutil.Equal(t, get(http.MethodGet, path).Code, http.StatusOK)
	}
	// Without a browser session the settings data route is refused by Takk, and
	// theme deletion plus unknown decide assets stay unreachable through Argus.
	testutil.Equal(t, get(http.MethodGet, "/api/v1/settings").Code, http.StatusUnauthorized)
	for _, path := range []string{"/api/v1/settings/themes/x", "/decide/themes.json"} {
		testutil.Equal(t, get(http.MethodGet, path).Code, http.StatusNotFound)
	}
	testutil.Equal(t, get(http.MethodDelete, "/api/v1/settings/themes/x").Code, http.StatusNotFound)
	// Argus owns board visibility, so Takk's archive routes stay closed.
	for _, path := range []string{"/api/v1/boards/1/archive", "/api/v1/boards/1/unarchive"} {
		testutil.Equal(t, get(http.MethodPost, path).Code, http.StatusNotFound)
	}
	// Decide asks for a Takk release notice on every open. Argus owns the
	// embedded version, so neither the proxy nor the embedded server serves one.
	testutil.Equal(t, get(http.MethodGet, "/api/v1/release").Code, http.StatusNotFound)
	direct, err := upstream.Client().Get(upstream.URL + "/api/v1/release")
	testutil.NoError(t, err)
	testutil.NoError(t, direct.Body.Close())
	testutil.Equal(t, direct.StatusCode, http.StatusNotFound)
}
