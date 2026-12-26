package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/skills"
	"github.com/argus-foundry/argus/internal/testutil"
	"golang.org/x/sys/unix"
)

func TestLocalFileRoots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	temp := t.TempDir()
	worktree := filepath.Join(home, "task one")
	scratch := filepath.Join(temp, "claude-501", strings.NewReplacer("/", "-", " ", "-", "_", "-").Replace(worktree))
	artifacts := filepath.Join(home, ".argus", "artifacts")
	codexHome := filepath.Join(home, ".codex")
	sessionID := "01a248d9-74bf-7c90-bd92-ec06d479ffb7"
	images := filepath.Join(codexHome, "generated_images", sessionID)
	for _, dir := range []string{worktree, scratch, artifacts, images} {
		testutil.NoError(t, os.MkdirAll(dir, 0o700))
	}
	overlay, err := skills.ArgusCodexHome()
	testutil.NoError(t, err)
	testutil.NoError(t, os.MkdirAll(overlay, 0o700))
	testutil.NoError(t, os.Symlink(filepath.Dir(images), filepath.Join(overlay, "generated_images")))
	tasks := []*model.Task{
		{Worktree: worktree, Archived: true, Backend: "codex", SessionID: sessionID},
		{Worktree: filepath.Join(home, "missing")},
		{Worktree: "relative"},
	}
	cfg := config.Config{Backends: map[string]config.Backend{"codex": {Command: "codex"}}}
	roots := localFileRoots(home, []string{temp}, 501, tasks, cfg, "")
	real := func(p string) string {
		t.Helper()
		path, err := filepath.EvalSymlinks(p)
		testutil.NoError(t, err)
		return path
	}
	physicalRoots := make(map[string]bool)
	for _, root := range roots {
		physicalRoots[root] = true
	}
	testutil.Equal(t, len(physicalRoots), 4)
	for _, path := range []string{worktree, scratch, artifacts, images} {
		testutil.Equal(t, localFileRoot(roots, filepath.Join(real(path), "report.txt")), real(path))
	}
	testutil.Equal(t, localFileRoot(roots, filepath.Join(real(temp), "claude-501", "unrelated", "report.txt")), "")
	testutil.Equal(t, localFileRoot(roots, filepath.Join(real(codexHome), "auth.json")), "")
	testutil.Equal(t, localFileRoot(roots, filepath.Join(real(codexHome), "generated_images", "unrelated", "output.png")), "")
	testutil.Equal(t, localFileRoot(roots, filepath.Join(overlay, "generated_images", sessionID, "output.png")), real(images))
}

func TestLocalFileScratchpad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	physical, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	// Stands in for macOS's /tmp -> /private/tmp alias.
	alias := filepath.Join(home, "tmp")
	testutil.NoError(t, os.Symlink(physical, alias))
	claude := filepath.Join(physical, "claude-501")
	scratch := filepath.Join(claude, "s", "336222383282", "scratchpad")
	write := func(path string) string {
		t.Helper()
		testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		testutil.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		return path
	}
	image := write(filepath.Join(scratch, "2332.png"))
	report := write(filepath.Join(scratch, "sub", "viewer-test.md"))
	outside := write(filepath.Join(claude, "s", "336222383282", "other", "report.txt"))
	wrongParent := write(filepath.Join(claude, "x", "scratchpad", "report.txt"))
	wrongID := write(filepath.Join(claude, "s", "12a", "scratchpad", "report.txt"))
	zshrc := write(filepath.Join(home, ".zshrc"))
	secret := write(filepath.Join(scratch, ".env"))
	testutil.NoError(t, os.Symlink(outside, filepath.Join(scratch, "escape.txt")))
	testutil.NoError(t, os.Symlink(secret, filepath.Join(scratch, "alias.txt")))
	// A scratchpad that is itself a link must not move the scope.
	testutil.NoError(t, os.MkdirAll(filepath.Join(claude, "s", "999"), 0o700))
	testutil.NoError(t, os.Symlink(home, filepath.Join(claude, "s", "999", "scratchpad")))

	for _, tc := range []struct {
		name, path, reason string
		code               int
	}{
		{"image", image, "", 200},
		{"nested markdown", report, "", 200},
		{"written temp alias", filepath.Join(alias, "claude-501", "s", "336222383282", "scratchpad", "2332.png"), "", 200},
		{"zshrc", zshrc, localFileOutside, 403},
		{"sibling of scratchpad", outside, localFileOutside, 403},
		{"not under s", wrongParent, localFileOutside, 403},
		{"non-numeric id", wrongID, localFileOutside, 403},
		{"session dir", filepath.Dir(scratch), localFileOutside, 403},
		{"symlink escape", filepath.Join(scratch, "escape.txt"), localFileOutside, 403},
		{"linked scratchpad", filepath.Join(claude, "s", "999", "scratchpad", ".zshrc"), localFileOutside, 403},
		{"secret", secret, localFileSecret, 403},
		{"secret through link", filepath.Join(scratch, "alias.txt"), localFileSecret, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roots := localFileRoots(home, []string{alias}, 501, nil, config.Config{}, tc.path)
			_, code, reason := resolveLocalFile(tc.path, home, roots, nil)
			testutil.Equal(t, code, tc.code)
			testutil.Equal(t, reason, tc.reason)
		})
	}
}

func TestLocalFileRoutes(t *testing.T) {
	home := t.TempDir()
	s, d := testServer(t)
	t.Setenv("HOME", home)
	worktree := filepath.Join(home, "agent")
	testutil.NoError(t, d.Add(&model.Task{ID: "agent", Name: "Agent", Worktree: worktree, Archived: true}))
	write := func(path, body string) string {
		t.Helper()
		full := filepath.Join(home, path)
		testutil.NoError(t, os.MkdirAll(filepath.Dir(full), 0o700))
		testutil.NoError(t, os.WriteFile(full, []byte(body), 0o600))
		return full
	}
	report := write("agent/report notes.md", "# Report")
	write("agent/sub/page.html", "<p>Report</p>")
	write("agent/diagram.svg", "<svg/>")
	outside := write("agent-elsewhere/report.txt", "unshared")
	secret := write("agent/.git/report.txt", "sensitive")
	testutil.NoError(t, os.Symlink(report, filepath.Join(worktree, "inside.md")))
	testutil.NoError(t, os.Symlink(outside, filepath.Join(worktree, "outside.txt")))
	testutil.NoError(t, os.Symlink(secret, filepath.Join(worktree, "alias.txt")))
	testutil.NoError(t, os.Link(outside, filepath.Join(worktree, "hard.txt")))
	testutil.NoError(t, unix.Mkfifo(filepath.Join(worktree, "pipe"), 0o600))
	big := write("agent/big.txt", "")
	huge := write("agent/huge.txt", "")
	testutil.NoError(t, os.Truncate(big, 26<<20))
	testutil.NoError(t, os.Truncate(huge, 201<<20))
	device, _, err := MintToken(d, "phone")
	testutil.NoError(t, err)

	handler := s.httpHandler()
	call := func(endpoint, path, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/local-files/"+endpoint+"?path="+url.QueryEscape(path), nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		testutil.Equal(t, w.Header().Get("Cache-Control"), "no-store")
		return w
	}
	for _, sample := range []struct {
		path, reason string
		code         int
	}{
		{outside, "outside the agent's folders", 403},
		{"~/agent/outside.txt", "outside the agent's folders", 403},
		{"~/agent/../agent-elsewhere/report.txt", "outside the agent's folders", 403},
		{"~/agent/.ENV.production", "secret files are never shown", 403},
		{"~/agent/.git/report.txt", "secret files are never shown", 403},
		{"~/agent/alias.txt", "secret files are never shown", 403},
		{"~/.argus/api-token", "secret files are never shown", 403},
		{"~/.argus/takk/agent.token", "secret files are never shown", 403},
		{"~/agent/pipe", "not a regular file", 403},
		{"~/agent/hard.txt", "not a regular file", 403},
		{"~/agent/missing", "file not found", 404},
		{"~/agent/sub", "not a regular file", 403},
	} {
		t.Run(sample.path, func(t *testing.T) {
			for _, endpoint := range []string{"meta", "raw"} {
				w := call(endpoint, sample.path, "test-token")
				testutil.Equal(t, w.Code, sample.code)
				var body struct{ Reason string }
				testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				testutil.Equal(t, body.Reason, sample.reason)
			}
		})
	}

	w := call("meta", "~/agent/inside.md", device)
	testutil.Equal(t, w.Code, 200)
	var meta localFileMeta
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &meta))
	testutil.True(t, meta.Allowed)
	testutil.Equal(t, meta.Name, "report notes.md")
	testutil.Equal(t, meta.Kind, "markdown")
	testutil.Equal(t, meta.Size, int64(8))
	w = call("raw", report, device)
	testutil.Equal(t, w.Code, 200)
	testutil.Equal(t, w.Body.String(), "# Report")
	testutil.Equal(t, w.Header().Get("Content-Type"), "text/markdown; charset=utf-8")
	testutil.Equal(t, w.Header().Get("X-Content-Type-Options"), "nosniff")
	testutil.Equal(t, w.Header().Get("Content-Disposition"), `inline; filename="report notes.md"`)

	for _, path := range []string{"~/agent/sub/page.html", "~/agent/diagram.svg"} {
		t.Run(path, func(t *testing.T) {
			w := call("raw", path, device)
			testutil.Equal(t, w.Code, 200)
			testutil.Contains(t, w.Header().Get("Content-Security-Policy"), "sandbox")
		})
	}
	w = call("meta", big, device)
	testutil.Equal(t, w.Code, 200)
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &meta))
	testutil.True(t, meta.TooLarge)
	testutil.Equal(t, meta.Kind, "other")
	w = call("raw", huge, device)
	testutil.Equal(t, w.Code, 413)
	testutil.Contains(t, w.Body.String(), `"reason":"file exceeds the 200 MiB download limit"`)
	rangeRequest := httptest.NewRequest(http.MethodGet, localFileRawPath+"?path="+url.QueryEscape(big), nil)
	rangeRequest.Header.Set("Authorization", "Bearer "+device)
	rangeRequest.Header.Set("Range", "bytes=0-3")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, rangeRequest)
	testutil.Equal(t, w.Code, http.StatusPartialContent)
	testutil.Equal(t, w.Header().Get("Content-Range"), "bytes 0-3/27262976")
	testutil.DeepEqual(t, w.Body.Bytes(), []byte{0, 0, 0, 0})

	for _, token := range []string{"", "wrong"} {
		t.Run("unauthorized "+token, func(t *testing.T) {
			w := call("meta", report, token)
			testutil.Equal(t, w.Code, 401)
			testutil.Contains(t, w.Body.String(), `"reason":`)
		})
	}
	_, err = s.ReadOnlyGet(t.Context(), "/api/local-files/raw?path="+url.QueryEscape(report))
	testutil.Error(t, err)
}

func TestLocalFileAppSession(t *testing.T) {
	s, d := testServer(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	worktree := filepath.Join(home, "viewer-worktree")
	testutil.NoError(t, os.Mkdir(worktree, 0o700))
	file := filepath.Join(worktree, "public.txt")
	testutil.NoError(t, os.WriteFile(file, []byte("shareable"), 0o600))
	testutil.NoError(t, d.Add(&model.Task{ID: "viewer-test", Name: "Viewer fixture", Worktree: worktree}))
	device, id, err := MintToken(d, "phone")
	testutil.NoError(t, err)
	handler := s.httpHandler()
	call := func(method, path, token, site string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://argus.tail.ts.net"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	viewerPath := localFileRawPath + "?path=" + url.QueryEscape(file)
	testutil.Equal(t, call("POST", localFileSessionPath, "", "", nil).Code, 401)
	testutil.Equal(t, call("POST", localFileSessionPath, device, "cross-site", nil).Code, 403)
	testutil.Equal(t, call("GET", viewerPath+"&token="+device, "", "", nil).Code, 401)
	testutil.Equal(t, call("PUT", localFileMetaPath, device, "", nil).Code, 405)
	mint := func(token string) *http.Cookie {
		t.Helper()
		w := call("POST", localFileSessionPath, token, "same-origin", nil)
		testutil.Equal(t, w.Code, 204)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("wanted one viewer cookie, got %d", len(cookies))
		}
		cookie := cookies[0]
		testutil.Equal(t, cookie.Name, localFileAppCookie)
		testutil.Equal(t, cookie.Path, LocalFilesBaseURL)
		testutil.Equal(t, cookie.SameSite, http.SameSiteStrictMode)
		testutil.Equal(t, cookie.MaxAge, int(localFileSessionMaxAge.Seconds()))
		testutil.True(t, cookie.Secure && cookie.HttpOnly)
		testutil.True(t, cookie.Value != token)
		return cookie
	}
	cookie := mint(device)
	read := call("GET", viewerPath, "", "same-origin", cookie)
	testutil.Equal(t, read.Code, 200)
	testutil.Equal(t, read.Body.String(), "shareable")
	testutil.Equal(t, call("GET", "/api/tasks", "", "", cookie).Code, 401)
	testutil.NoError(t, d.RevokeAPIToken(id))
	testutil.Equal(t, call("GET", viewerPath, "", "", cookie).Code, 401)

	master := mint("test-token")
	testutil.Equal(t, call("GET", viewerPath, "", "same-origin", master).Code, 200)
	out := call("DELETE", localFileSessionPath, "", "", master)
	testutil.Equal(t, out.Code, 204)
	testutil.Equal(t, out.Result().Cookies()[0].MaxAge, -1)
	testutil.Equal(t, call("GET", viewerPath, "", "", master).Code, 401)

	expired := mint("test-token")
	s.localFileSessions.mu.Lock()
	s.localFileSessions.sessions[expired.Value] = localFileSession{expires: time.Now().Add(-time.Second)}
	s.localFileSessions.mu.Unlock()
	testutil.Equal(t, call("GET", viewerPath, "", "", expired).Code, 401)
	replacement := mint("test-token")
	testutil.False(t, s.validLocalFileSession(expired.Value))
	testutil.True(t, s.validLocalFileSession(replacement.Value))
}
