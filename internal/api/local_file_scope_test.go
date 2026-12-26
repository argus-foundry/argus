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

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
	"golang.org/x/sys/unix"
)

func writeScopeFile(t *testing.T, path string) string {
	t.Helper()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	testutil.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	return path
}

func TestLocalFileExtraWriteRoutes(t *testing.T) {
	home := t.TempDir()
	s, d := testServer(t)
	t.Setenv("HOME", home)
	write := func(path string) string { return writeScopeFile(t, filepath.Join(home, path)) }
	report := write(".sketch/staging/foo/report.html")
	write(".sketch/credentials.prod-backup.json")
	write(".sketch/private/plan.md")
	write(".sketch/other-private/plan.md")
	write("proj-out/notes.md")
	write("notes/one.md")
	write("notes/two.md")
	write("elsewhere/outside.md")
	write(".kube/notes.md")
	testutil.NoError(t, os.Symlink(filepath.Join(home, "elsewhere"), filepath.Join(home, ".sketch", "escape")))
	testutil.NoError(t, os.Symlink(filepath.Join(home, ".sketch", "private"), filepath.Join(home, ".sketch", "door")))
	testutil.NoError(t, os.Symlink(filepath.Join(home, ".sketch", "private", "plan.md"), filepath.Join(home, ".sketch", "plan-link.md")))
	testutil.NoError(t, d.SetConfigValue("sandbox.extra_write", "~/.sketch,~/notes/one.md"))
	testutil.NoError(t, d.SetConfigValue("sandbox.deny_read", "~/.sketch/private"))
	testutil.NoError(t, d.SetProject("p", config.Project{Path: home, Sandbox: config.ProjectSandboxConfig{
		ExtraWrite: []string{filepath.Join(home, "proj-out")},
	}}))
	testutil.NoError(t, d.SetProject("q", config.Project{Path: home, Sandbox: config.ProjectSandboxConfig{
		DenyRead: []string{"~/.sketch/other-private"},
	}}))

	handler := s.httpHandler()
	for _, tc := range []struct {
		name, path, reason string
		code               int
	}{
		{"home spelling", "~/.sketch/staging/foo/report.html", "", 200},
		{"absolute spelling", report, "", 200},
		{"project entry", "~/proj-out/notes.md", "", 200},
		{"file entry", "~/notes/one.md", "", 200},
		{"beside file entry", "~/notes/two.md", localFileOutside, 403},
		{"unconfigured folder", "~/elsewhere/outside.md", localFileOutside, 403},
		{"credential backup", "~/.sketch/credentials.prod-backup.json", localFileSecret, 403},
		{"global deny_read", "~/.sketch/private/plan.md", localFileDenyRead, 403},
		{"project deny_read", "~/.sketch/other-private/plan.md", localFileDenyRead, 403},
		{"denied through link", "~/.sketch/door/plan.md", localFileDenyRead, 403},
		{"denied in another case", "~/.sketch/PRIVATE/plan.md", localFileDenyRead, 403},
		{"built-in denial", "~/.kube/notes.md", localFileDenyRead, 403},
		{"file link into denied folder", "~/.sketch/plan-link.md", localFileDenyRead, 403},
		{"symlink escape", "~/.sketch/escape/outside.md", localFileOutside, 403},
		{"dot dot", "~/.sketch/../elsewhere/outside.md", localFileOutside, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, endpoint := range []string{"meta", "raw"} {
				req := httptest.NewRequest(http.MethodGet, "/api/local-files/"+endpoint+"?path="+url.QueryEscape(tc.path), nil)
				req.Header.Set("Authorization", "Bearer test-token")
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				testutil.Equal(t, w.Code, tc.code)
				if tc.code != 200 {
					var body struct{ Reason string }
					testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
					testutil.Equal(t, body.Reason, tc.reason)
				}
			}
		})
	}
}

func TestExtraWriteRootBreadth(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	home := filepath.Join(base, "users", "me")
	t.Setenv("HOME", home)
	temp := filepath.Join(base, "scratch", "tmp")
	for _, dir := range []string{
		temp + "/mine", home + "/.argus/artifacts", home + "/.config/tool", home + "/Library/Caches", home + "/.sketch",
	} {
		testutil.NoError(t, os.MkdirAll(dir, 0o700))
	}
	writeScopeFile(t, home+"/a.md")
	testutil.NoError(t, os.Symlink(home, filepath.Join(base, "homelink")))
	testutil.NoError(t, os.Symlink(home+"/.sketch", home+"/sketchlink"))

	for _, tc := range []struct {
		entry   string
		allowed bool
	}{
		{"/", false}, {"~", false}, {"~/", false}, {home, false}, {filepath.Dir(home), false}, {base, false},
		{filepath.Join(base, "homelink"), false}, {"/usr", false}, {"/System/Library", false},
		{"~/.argus", false}, {"~/.config", false}, {"~/Library", false},
		{temp, false}, {filepath.Dir(temp), false},
		{"relative", false}, {"~/.sketch/../.sketch", false}, {"~/missing", false}, {"~/sketchlink", false}, {"  ", false},
		{"~/.sketch", true}, {"~/.sketch/", true}, {"~/.config/tool", true}, {"~/Library/Caches", true},
		{temp + "/mine", true}, {"~/a.md", true},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			roots := map[string]string{}
			cfg := config.Config{Sandbox: config.SandboxConfig{ExtraWrite: []string{tc.entry}}}
			addExtraWriteRoots(roots, home, []string{temp}, cfg)
			testutil.Equal(t, len(roots) > 0, tc.allowed)
		})
	}
}

func TestLocalFileSecretVariants(t *testing.T) {
	for _, tc := range []struct {
		path   string
		secret bool
	}{
		{"a/credentials.json", true},
		{"a/credentials.prod-backup.json", true},
		{"a/credentials.json.bak", true},
		{"a/Credentials.JSON~", true},
		{"a/credentials (1).json", true},
		{"a/credentials.json.2026-01-02", true},
		{"a/credentials.json.gz", true},
		{"a/credentials", true},
		{"a/credentials-prod", true},
		{"a/client_secret_123.json", true},
		{"a/prod.secrets.env", true},
		{"a/secrets.prod.yml", true},
		{"a/.secrets.yaml.swp", true},
		{"a/auth.json.bak", true},
		{"a/auth.prod.json", true},
		{"a/server.key.old", true},
		{"a/server.pem.1", true},
		{"a/id_rsa.bak", true},
		{"a/id_ed25519_backup", true},
		{"a/.netrc.old", true},
		{"a/.npmrc-copy", true},
		{"a/secrets.json/x.md", true},
		{"a/secrets-management.md", false},
		{"a/credentials-rotation.html", false},
		{"a/auth.go", false},
		{"a/auth-flow.png", false},
		{"a/oauth.json", false},
		{"a/authors.json", false},
		{"a/secretary.json", false},
		{"a/secrets.example.yml", false},
		{"internal/secrets/resolver.go", false},
		{"a/report.html.bak", false},
		{"a/notes-2026.md", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			testutil.Equal(t, localFileSecretPath("/x/"+tc.path), tc.secret)
		})
	}
}

func TestExtraWriteRootChecks(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	home := filepath.Join(base, "users", "me")
	t.Setenv("HOME", home)
	temp := filepath.Join(base, "scratch", "tmp")
	testutil.NoError(t, os.MkdirAll(temp, 0o700))
	testutil.NoError(t, os.MkdirAll(home+"/.sketch", 0o700))
	testutil.NoError(t, unix.Mkfifo(home+"/pipe", 0o600))
	testutil.NoError(t, os.Symlink(temp, base+"/tmpalias"))
	testutil.NoError(t, os.Symlink("/", base+"/rootlink"))
	roots := func(entry string, temps ...string) map[string]string {
		m := map[string]string{}
		addExtraWriteRoots(m, home, temps, config.Config{Sandbox: config.SandboxConfig{ExtraWrite: []string{entry}}})
		return m
	}
	for name, tc := range map[string]struct {
		entry string
		temps []string
	}{
		"temp given as alias":       {temp, []string{base + "/tmpalias"}},
		"system child through link": {base + "/rootlink/usr", nil},
		"fifo":                      {"~/pipe", nil},
	} {
		t.Run(name, func(t *testing.T) { testutil.Equal(t, len(roots(tc.entry, tc.temps...)), 0) })
	}
	t.Run("padded", func(t *testing.T) { testutil.True(t, len(roots("  ~/.sketch \n")) > 0) })
	t.Run("both spellings", func(t *testing.T) {
		alias := base + "/h"
		testutil.NoError(t, os.Symlink(home, alias))
		got := map[string]string{}
		addExtraWriteRoots(got, alias, nil, config.Config{Sandbox: config.SandboxConfig{ExtraWrite: []string{"~/.sketch"}}})
		testutil.Equal(t, got[alias+"/.sketch"], home+"/.sketch")
		testutil.Equal(t, got[home+"/.sketch"], home+"/.sketch")
	})
}

func TestLocalFileDeniedFoldsCase(t *testing.T) {
	// Lexical only: nothing exists, so file identity cannot rescue case folding.
	testutil.True(t, localFileDenied("/nope/PRIVATE/x", []string{"/nope/private"}))
}

func TestLocalFileExtraWriteRefusals(t *testing.T) {
	home := t.TempDir()
	s, d := testServer(t)
	t.Setenv("HOME", home)
	writeScopeFile(t, home+"/out/ok.md")
	writeScopeFile(t, home+"/out/private/keep.md")
	testutil.NoError(t, os.Symlink(home+"/out/ok.md", home+"/out/private/link.md"))
	testutil.NoError(t, d.SetConfigValue("sandbox.extra_write", "~/out,/private/tmp,/tmp"))
	testutil.NoError(t, d.SetConfigValue("sandbox.deny_read", "~/out/private"))
	f, err := os.CreateTemp("/tmp", "argus-viewer-*.md")
	testutil.NoError(t, err)
	f.Close()
	defer os.Remove(f.Name()) //nolint:errcheck // best-effort cleanup
	h := s.httpHandler()
	for _, p := range []string{"~/out/private/link.md", "~/out/private/missing.md", f.Name()} {
		t.Run(p, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/local-files/meta?path="+url.QueryEscape(p), nil)
			req.Header.Set("Authorization", "Bearer test-token")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			testutil.Equal(t, w.Code, 403)
		})
	}
}

func TestLocalFileSecretSuffixes(t *testing.T) {
	for _, p := range []string{
		"a/server.key.orig", "a/server.key.original", "a/server.key.save", "a/server.key.saved", "a/server.key.prev",
		"a/server.key.previous", "a/server.key.disabled", "a/server.key.swo", "a/server.key.tmp", "a/server.key.tgz",
		"a/server.key.zip", "a/server.key.tar", "a/server.key.bz2", "a/server.key.xz", "a/server.key.zst",
		"a/server.key.gpg", "a/server.key.age", "a/server.key.enc", "a/server.key#", "a/#server.key#",
		"a/secrets.toml", "a/secrets.ini", "a/secrets.conf", "a/secrets.cfg", "a/secrets.properties",
		"a/secrets.xml", "a/secrets.txt", "a/secrets.plist", "a/secrets.csv", "a/secrets.sh", "a/secrets.tfvars",
		"a/credential.json", "a/.id_rsa.swp", "a/id_rsa.pub",
	} {
		t.Run(p, func(t *testing.T) { testutil.True(t, localFileSecretPath("/x/"+p)) })
	}
	for _, p := range []string{"a/secrets.sample.yml", "a/secrets.template.yml", "a/auth.yml", "a/auth.md"} {
		t.Run(p, func(t *testing.T) { testutil.False(t, localFileSecretPath("/x/"+p)) })
	}
	testutil.True(t, localFileSecretPath("/x/API-TOKEN"))
}

func TestLocalFileExtraWriteTempTree(t *testing.T) {
	for _, p := range []string{"#auth.json#", "#id_rsa#", ".secrets", ".secret"} {
		t.Run(p, func(t *testing.T) { testutil.True(t, localFileSecretPath("/x/"+p)) })
	}
	home := t.TempDir()
	s, d := testServer(t)
	t.Setenv("HOME", home)
	// The physical temp tree: /private/tmp on macOS, /tmp on Linux.
	tmp, err := filepath.EvalSymlinks("/tmp")
	testutil.NoError(t, err)
	testutil.NoError(t, d.SetConfigValue("sandbox.extra_write", tmp))
	f, err := os.CreateTemp(tmp, "argus-viewer-*.md")
	testutil.NoError(t, err)
	f.Close()
	defer os.Remove(f.Name()) //nolint:errcheck // best-effort cleanup
	req := httptest.NewRequest(http.MethodGet, "/api/local-files/meta?path="+url.QueryEscape(f.Name()), nil)
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.httpHandler().ServeHTTP(w, req)
	testutil.Equal(t, w.Code, 403)
}

func TestExtraWriteRootRejectsSymlinkedParent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeScopeFile(t, home+"/private/foo/a.md")
	testutil.NoError(t, os.MkdirAll(home+"/.sketch", 0o700))
	testutil.NoError(t, os.Symlink(home+"/private", home+"/.sketch/staging"))
	roots := map[string]string{}
	addExtraWriteRoots(roots, home, nil, config.Config{Sandbox: config.SandboxConfig{ExtraWrite: []string{"~/.sketch/staging/foo"}}})
	testutil.Equal(t, len(roots), 0)
}

func TestLocalFileSecretVariantSpellings(t *testing.T) {
	for _, p := range []string{
		"credential\u017f.json", "\u017fecrets.yml", "auth.j\u017fon", "id_r\u017fa", ".\u017f\u017fh/config",
		"credentials.json.prod", "credentials.json.dist", "credentials.prod", "secrets.env.local", "secrets.yml.local",
		"secrets.yml.j2", "server.key.bak2", "server.key.backup1", "server.key.20260102T1200Z", "server.key.production",
		"secrets.json.orig2", "id_rsa.bk", "auth.json.bk", "clientSecret.json", "credentials2.json", "credentials.db",
		"credentials.json.2026-01-02T10:00:00Z",
	} {
		t.Run(p, func(t *testing.T) { testutil.True(t, localFileSecretPath("/x/"+p)) })
	}
	for _, p := range []string{"query.key.ts", "primary.key.css", "query.key.sql", "secrets.json.md", ".github/ci.yml", "secretary.json"} {
		t.Run(p, func(t *testing.T) { testutil.False(t, localFileSecretPath("/x/"+p)) })
	}
}

func TestResolveLocalFileRefusesOverlongPaths(t *testing.T) {
	for name, path := range map[string]string{
		"component": "/x/" + strings.Repeat("a", 256),
		"total":     "/x" + strings.Repeat("/a.1", 1100),
	} {
		t.Run(name, func(t *testing.T) {
			_, code, reason := resolveLocalFile(path, "/x", map[string]string{"/x": "/x"}, nil)
			testutil.Equal(t, code, http.StatusForbidden)
			testutil.Equal(t, reason, localFileOutside)
		})
	}
}
