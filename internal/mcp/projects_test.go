package mcp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func testProjectServer(t *testing.T) (*Server, *db.DB) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	s := New(d, 0, "")
	s.SetProjectManager(d)
	return s, d
}

func initMCPRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	run("commit", "--allow-empty", "-m", "init")
	return dir
}

func callProject(t *testing.T, s *Server, name, args string) ToolCallResult {
	t.Helper()
	resp := doRequest(t, s, "tools/call", ToolCallParams{Name: name, Arguments: json.RawMessage(args)})
	testutil.NoError(t, respErr(resp))
	return callResult(t, resp)
}

func TestToolsList_ProjectsOnlyWhenWired(t *testing.T) {
	s := testServer()
	resp := doRequest(t, s, "tools/list", nil)
	testutil.NoError(t, respErr(resp))
	raw, _ := json.Marshal(resp.Result)
	var list ToolsListResult
	testutil.NoError(t, json.Unmarshal(raw, &list))
	for _, tool := range list.Tools {
		if tool.Name == "project_list" || tool.Name == "project_create" || tool.Name == "project_update" || tool.Name == "project_delete" {
			t.Fatalf("unexpected project tool %s without SetProjectManager", tool.Name)
		}
	}

	wired, _ := testProjectServer(t)
	resp = doRequest(t, wired, "tools/list", nil)
	testutil.NoError(t, respErr(resp))
	raw, _ = json.Marshal(resp.Result)
	testutil.NoError(t, json.Unmarshal(raw, &list))
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"project_list", "project_create", "project_update"} {
		if !names[want] {
			t.Errorf("missing tool %s", want)
		}
	}
	if names["project_delete"] {
		t.Fatal("project_delete must not be exposed")
	}
}

func TestProjectCreate_HappyPathVisibleImmediately(t *testing.T) {
	s, d := testProjectServer(t)
	repo := initMCPRepo(t)
	args, err := json.Marshal(map[string]string{"name": "holyarrs", "path": repo})
	testutil.NoError(t, err)

	cr := callProject(t, s, "project_create", string(args))
	if cr.IsError {
		t.Fatalf("project_create: %s", cr.Content[0].Text)
	}
	var got projectView
	testutil.NoError(t, json.Unmarshal([]byte(cr.Content[0].Text), &got))
	testutil.Equal(t, got.Name, "holyarrs")
	testutil.Equal(t, got.Path, repo)
	testutil.Equal(t, got.SandboxMode, "inherit")
	if got.Branch == "" {
		t.Fatal("expected a default branch")
	}

	listed := callProject(t, s, "project_list", `{}`)
	if listed.IsError {
		t.Fatalf("project_list: %s", listed.Content[0].Text)
	}
	testutil.Contains(t, listed.Content[0].Text, "holyarrs")

	rows, err := d.Projects()
	testutil.NoError(t, err)
	testutil.Equal(t, rows["holyarrs"].Path, repo)
	_, ok := d.Config().Projects["holyarrs"]
	testutil.Equal(t, ok, true)
}

func TestProjectCreate_Validation(t *testing.T) {
	s, d := testProjectServer(t)
	repo := initMCPRepo(t)
	okArgs, err := json.Marshal(map[string]string{"name": "app", "path": repo})
	testutil.NoError(t, err)
	cr := callProject(t, s, "project_create", string(okArgs))
	if cr.IsError {
		t.Fatalf("seed create: %s", cr.Content[0].Text)
	}

	missing := filepath.Join(t.TempDir(), "no-such-repo")
	plain := t.TempDir()
	file := filepath.Join(t.TempDir(), "file")
	testutil.NoError(t, os.WriteFile(file, []byte("x"), 0o644))

	for _, tc := range []struct {
		name string
		args string
		want string
	}{
		{"duplicate", string(okArgs), "already exists"},
		{"missing path", `{"name":"gone","path":"` + missing + `"}`, "does not exist"},
		{"not a directory", `{"name":"file","path":"` + file + `"}`, "not a directory"},
		{"not a git repo", `{"name":"plain","path":"` + plain + `"}`, "not a git repository"},
		{"empty name", `{"name":"","path":"` + repo + `"}`, "invalid project name"},
		{"slash name", `{"name":"a/b","path":"` + repo + `"}`, "invalid project name"},
		{"missing required path", `{"name":"nopath"}`, "path is required"},
		{"relative path", `{"name":"rel2","path":"."}`, "absolute"},
		{"option-like branch", `{"name":"br","path":"` + repo + `","branch":"--lock"}`, "invalid branch"},
		{"apple events", `{"name":"ae","path":"` + repo + `","allow_apple_events":["com.apple.x"]}`, "allow_apple_events"},
		{"sandbox disabled", `{"name":"sand","path":"` + repo + `","sandbox_mode":"disabled"}`, "not allowed"},
		{"sandbox grants", `{"name":"grant","path":"` + repo + `","extra_write":["/tmp"]}`, "extra_write"},
		{"unknown backend", `{"name":"be","path":"` + repo + `","backend":"nope"}`, "unknown backend"},
		{"unknown profile", `{"name":"pr","path":"` + repo + `","profile":"ghost"}`, "unknown profile"},
		{"unknown account", `{"name":"ac","path":"` + repo + `","account":"ghost"}`, "unknown account"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := callProject(t, s, "project_create", tc.args)
			if !got.IsError {
				t.Fatalf("expected error, got %s", got.Content[0].Text)
			}
			testutil.Contains(t, got.Content[0].Text, tc.want)
		})
	}

	rows, err := d.Projects()
	testutil.NoError(t, err)
	testutil.Equal(t, len(rows), 1)
}

func TestProjectUpdate_PartialAndRename(t *testing.T) {
	s, d := testProjectServer(t)
	repo := initMCPRepo(t)
	other := initMCPRepo(t)
	args, err := json.Marshal(map[string]string{"name": "app", "path": repo, "branch": "main"})
	testutil.NoError(t, err)
	cr := callProject(t, s, "project_create", string(args))
	if cr.IsError {
		t.Fatalf("seed: %s", cr.Content[0].Text)
	}

	upd, err := json.Marshal(map[string]string{"name": "app", "path": other, "backend": "claude"})
	testutil.NoError(t, err)
	got := callProject(t, s, "project_update", string(upd))
	if got.IsError {
		t.Fatalf("update: %s", got.Content[0].Text)
	}
	var view projectView
	testutil.NoError(t, json.Unmarshal([]byte(got.Content[0].Text), &view))
	testutil.Equal(t, view.Path, other)
	testutil.Equal(t, view.Backend, "claude")
	testutil.Equal(t, view.Branch, "main")

	ren := callProject(t, s, "project_update", `{"name":"app","new_name":"renamed"}`)
	if ren.IsError {
		t.Fatalf("rename: %s", ren.Content[0].Text)
	}
	rows, err := d.Projects()
	testutil.NoError(t, err)
	_, old := rows["app"]
	testutil.Equal(t, old, false)
	testutil.Equal(t, rows["renamed"].Path, other)

	missing := callProject(t, s, "project_update", `{"name":"nope","path":"`+repo+`"}`)
	if !missing.IsError {
		t.Fatal("expected not found")
	}
	testutil.Contains(t, missing.Content[0].Text, "not found")

	disabled := callProject(t, s, "project_update", `{"name":"renamed","sandbox_mode":"disabled"}`)
	if !disabled.IsError {
		t.Fatal("expected sandbox reject")
	}
}

func TestProjectTools_Unwired(t *testing.T) {
	s := testServer()
	for _, name := range []string{"project_list", "project_create", "project_update"} {
		t.Run(name, func(t *testing.T) {
			cr := callProject(t, s, name, `{"name":"x","path":"/tmp"}`)
			if !cr.IsError {
				t.Fatalf("expected error for unwired %s", name)
			}
			testutil.Contains(t, cr.Content[0].Text, "not configured")
		})
	}
}

func TestProjectCreate_APIGetSeesProject(t *testing.T) {
	s, d := testProjectServer(t)
	s.SetAPIGetter(func(_ context.Context, path string) (APIGetResult, error) {
		rows, err := d.Projects()
		if err != nil {
			return APIGetResult{}, err
		}
		names := make([]string, 0, len(rows))
		for n := range rows {
			names = append(names, n)
		}
		body, _ := json.Marshal(map[string]any{"projects": names, "path": path})
		return APIGetResult{Status: 200, ContentType: "application/json", Body: body}, nil
	})
	repo := initMCPRepo(t)
	args, err := json.Marshal(map[string]string{"name": "holyarrs", "path": repo})
	testutil.NoError(t, err)
	cr := callProject(t, s, "project_create", string(args))
	if cr.IsError {
		t.Fatalf("create: %s", cr.Content[0].Text)
	}
	got := callProject(t, s, "argus_api_get", `{"path":"/api/projects"}`)
	if got.IsError {
		t.Fatalf("api get: %s", got.Content[0].Text)
	}
	testutil.Contains(t, got.Content[0].Text, "holyarrs")
}

func TestProjectCreate_OptionalFields(t *testing.T) {
	s, d := testProjectServer(t)
	repo := initMCPRepo(t)
	writeLibraryProfile(t, "lean", "")
	args, err := json.Marshal(map[string]any{
		"name":         "app",
		"path":         repo,
		"branch":       "origin/main",
		"backend":      "claude",
		"profile":      "lean",
		"sandbox_mode": "enabled",
	})
	testutil.NoError(t, err)
	cr := callProject(t, s, "project_create", string(args))
	if cr.IsError {
		t.Fatalf("create: %s", cr.Content[0].Text)
	}
	rows, err := d.Projects()
	testutil.NoError(t, err)
	p := rows["app"]
	testutil.Equal(t, p.Branch, "origin/main")
	testutil.Equal(t, p.Backend, "claude")
	testutil.Equal(t, p.Profile, "lean")
	if p.Sandbox.Enabled == nil || !*p.Sandbox.Enabled {
		t.Fatalf("sandbox = %#v", p.Sandbox.Enabled)
	}
}

func TestProjectList_Empty(t *testing.T) {
	s, _ := testProjectServer(t)
	cr := callProject(t, s, "project_list", `{}`)
	if cr.IsError {
		t.Fatalf("list: %s", cr.Content[0].Text)
	}
	testutil.Contains(t, cr.Content[0].Text, `"projects"`)
}

func TestProjectCreate_AccountAndTildePath(t *testing.T) {
	s, d := testProjectServer(t)
	home := os.Getenv("HOME")
	repo := filepath.Join(home, "holyarrs")
	testutil.NoError(t, os.MkdirAll(repo, 0o755))
	initMCPRepoAt(t, repo)
	acctDir := t.TempDir()
	testutil.NoError(t, d.SetAccount("work", config.Account{ClaudeConfigDir: acctDir}))

	args, err := json.Marshal(map[string]string{"name": "holyarrs", "path": "~/holyarrs", "account": "work"})
	testutil.NoError(t, err)
	cr := callProject(t, s, "project_create", string(args))
	if cr.IsError {
		t.Fatalf("create: %s", cr.Content[0].Text)
	}
	var view projectView
	testutil.NoError(t, json.Unmarshal([]byte(cr.Content[0].Text), &view))
	testutil.Equal(t, view.Path, repo)
	testutil.Equal(t, view.Account, "work")
	testutil.Equal(t, d.Config().ProjectAccounts["holyarrs"], "work")
}

func TestProjectCreate_InvalidJSONAndSandboxObject(t *testing.T) {
	s, _ := testProjectServer(t)
	repo := initMCPRepo(t)
	bad := callProject(t, s, "project_create", `"nope"`)
	if !bad.IsError {
		t.Fatal("expected invalid JSON error")
	}
	obj := callProject(t, s, "project_create", `{"name":"x","path":"`+repo+`","sandbox":{"enabled":false}}`)
	if !obj.IsError {
		t.Fatal("expected sandbox object reject")
	}
	deny := callProject(t, s, "project_create", `{"name":"x","path":"`+repo+`","deny_read":["/secret"]}`)
	if !deny.IsError {
		t.Fatal("expected deny_read reject")
	}
	mode := callProject(t, s, "project_create", `{"name":"x","path":"`+repo+`","sandbox_mode":"maybe"}`)
	if !mode.IsError {
		t.Fatal("expected sandbox_mode reject")
	}
	rel := callProject(t, s, "project_create", `{"name":"rel","path":"`+repo+`","profile":"default"}`)
	if rel.IsError {
		t.Fatalf("default profile: %s", rel.Content[0].Text)
	}
}

func TestProjectUpdate_MoreFields(t *testing.T) {
	s, d := testProjectServer(t)
	repo := initMCPRepo(t)
	acctDir := t.TempDir()
	testutil.NoError(t, d.SetAccount("work", config.Account{ClaudeConfigDir: acctDir}))
	writeLibraryProfile(t, "lean", "")
	args, err := json.Marshal(map[string]string{"name": "app", "path": repo, "sandbox_mode": "enabled"})
	testutil.NoError(t, err)
	cr := callProject(t, s, "project_create", string(args))
	if cr.IsError {
		t.Fatalf("seed: %s", cr.Content[0].Text)
	}

	upd := callProject(t, s, "project_update", `{"name":"app","branch":"dev","profile":"lean","account":"work","sandbox_mode":"enabled"}`)
	if upd.IsError {
		t.Fatalf("update: %s", upd.Content[0].Text)
	}
	var view projectView
	testutil.NoError(t, json.Unmarshal([]byte(upd.Content[0].Text), &view))
	testutil.Equal(t, view.Branch, "dev")
	testutil.Equal(t, view.Profile, "lean")
	testutil.Equal(t, view.Account, "work")
	testutil.Equal(t, view.SandboxMode, "enabled")

	clear := callProject(t, s, "project_update", `{"name":"app","account":"","profile":""}`)
	if clear.IsError {
		t.Fatalf("clear: %s", clear.Content[0].Text)
	}
	var cleared projectView
	testutil.NoError(t, json.Unmarshal([]byte(clear.Content[0].Text), &cleared))
	testutil.Equal(t, cleared.Account, "")
	testutil.Equal(t, cleared.Profile, "")

	if bad := callProject(t, s, "project_update", `"nope"`); !bad.IsError {
		t.Fatal("expected invalid JSON")
	}
	if bad := callProject(t, s, "project_update", `{"name":""}`); !bad.IsError {
		t.Fatal("expected name required")
	}
	if bad := callProject(t, s, "project_update", `{"name":"app","path":"/no/such"}`); !bad.IsError {
		t.Fatal("expected bad path")
	}
	if bad := callProject(t, s, "project_update", `{"name":"app","backend":"nope"}`); !bad.IsError {
		t.Fatal("expected bad backend")
	}
	if bad := callProject(t, s, "project_update", `{"name":"app","profile":"ghost"}`); !bad.IsError {
		t.Fatal("expected bad profile")
	}
	if bad := callProject(t, s, "project_update", `{"name":"app","account":"ghost"}`); !bad.IsError {
		t.Fatal("expected bad account")
	}
	if bad := callProject(t, s, "project_update", `{"name":"app","new_name":"a/b"}`); !bad.IsError {
		t.Fatal("expected bad rename")
	}
	if bad := callProject(t, s, "project_update", `{"name":"app","sandbox":{}}`); !bad.IsError {
		t.Fatal("expected sandbox reject")
	}
}

func TestProjectUpdate_RejectedCallChangesNothing(t *testing.T) {
	s, d := testProjectServer(t)
	repo := initMCPRepo(t)
	on := true
	seed := config.Project{Path: repo, Branch: "main", Sandbox: config.ProjectSandboxConfig{
		Enabled: &on, DenyRead: []string{"/secret"}, ExtraWrite: []string{"/scratch"}, AllowAppleEvents: []string{"com.apple.Notes"},
	}}
	testutil.NoError(t, d.SetProject("app", seed))
	testutil.NoError(t, d.SetProject("taken", config.Project{Path: repo}))

	for _, tc := range []struct{ name, args, want string }{
		{"inherit on enabled", `{"name":"app","new_name":"app2","sandbox_mode":"inherit"}`, "back to inherit"},
		{"empty mode on enabled", `{"name":"app","sandbox_mode":""}`, "back to inherit"},
		{"bad path", `{"name":"app","new_name":"app2","path":"/no/such"}`, "does not exist"},
		{"bad backend", `{"name":"app","new_name":"app2","backend":"nope"}`, "unknown backend"},
		{"bad profile", `{"name":"app","new_name":"app2","profile":"ghost"}`, "unknown profile"},
		{"bad account", `{"name":"app","new_name":"app2","account":"ghost"}`, "unknown account"},
		{"bad branch", `{"name":"app","new_name":"app2","branch":"-x"}`, "invalid branch"},
		{"rename onto existing", `{"name":"app","new_name":"taken","branch":"dev"}`, "already exists"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := callProject(t, s, "project_update", tc.args)
			if !got.IsError {
				t.Fatalf("expected error, got %s", got.Content[0].Text)
			}
			testutil.Contains(t, got.Content[0].Text, tc.want)
			rows, err := d.Projects()
			testutil.NoError(t, err)
			testutil.DeepEqual(t, rows["app"], seed)
		})
	}

	ok := callProject(t, s, "project_update", `{"name":"app","branch":"dev"}`)
	if ok.IsError {
		t.Fatalf("update: %s", ok.Content[0].Text)
	}
	rows, err := d.Projects()
	testutil.NoError(t, err)
	want := seed
	want.Branch = "dev"
	testutil.DeepEqual(t, rows["app"], want)
}

func initMCPRepoAt(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	run("commit", "--allow-empty", "-m", "init")
}
