package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/lumi"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

type fakeLumi struct {
	sessions  []LumiSession
	prompt    *lumi.Prompt
	answer    LumiAnswerResult
	answerErr error
	sendErr   error
	queued    bool
	pr        LumiPR
	prErr     error
	projects  []string

	sent       []string
	sentFrom   string
	answered   []lumi.Answer
	answeredID string
	merged     string
	opened     LumiPROpen
	feed       lumi.Feed
	source     string
	lines      []string
	actErr     error
	changes    lumi.Changes
	chgErr     error
}

func (f *fakeLumi) Sessions(context.Context) ([]LumiSession, error) { return f.sessions, nil }
func (f *fakeLumi) Projects(context.Context) ([]string, error)      { return f.projects, nil }
func (f *fakeLumi) Activity(context.Context, string, int) (lumi.Feed, string, []string, error) {
	return f.feed, f.source, f.lines, f.actErr
}
func (f *fakeLumi) Changes(context.Context, string) (lumi.Changes, error) { return f.changes, f.chgErr }
func (f *fakeLumi) Pending(context.Context, string) (*lumi.Prompt, error) { return f.prompt, nil }
func (f *fakeLumi) Answer(_ context.Context, _, pid string, a lumi.Answer) (LumiAnswerResult, error) {
	f.answered, f.answeredID = append(f.answered, a), pid
	return f.answer, f.answerErr
}
func (f *fakeLumi) Send(_ context.Context, _, text string, enter bool, fromTask string) (bool, error) {
	f.sentFrom = fromTask
	f.sent = append(f.sent, text)
	if enter {
		f.sent = append(f.sent, "<enter>")
	}
	return f.queued, f.sendErr
}
func (f *fakeLumi) PRStatus(context.Context, string) (LumiPR, error) { return f.pr, f.prErr }
func (f *fakeLumi) PROpen(_ context.Context, _ string, o LumiPROpen) (LumiPR, error) {
	f.opened = o
	return f.pr, f.prErr
}
func (f *fakeLumi) PRMerge(_ context.Context, _, m string) (LumiPR, error) {
	f.merged = m
	return f.pr, f.prErr
}

func lumiSessions() []LumiSession {
	return []LumiSession{
		{ID: "abc123", Name: "fix-login", Project: "myapp", Status: "in_progress", Live: true, ElapsedSeconds: 600},
		{ID: "zzz999", Name: "billing-page", Project: "myapp", Status: "in_progress", Live: true, Idle: true, ElapsedSeconds: 7200},
		{ID: "nnn111", Name: "add-search", Project: "web", Status: "in_progress", Live: true, NeedsInput: true, ElapsedSeconds: 30},
		{ID: "def456", Name: "add-tests", Project: "myapp", Status: "complete"},
	}
}

func lumiServer(t *testing.T) (*Server, *fakeLumi, *mockTaskDB, string) {
	t.Helper()
	s, taskDB, _ := testServerWithTasks()
	f := &fakeLumi{sessions: lumiSessions(), projects: []string{"myapp", "web", "data-pipeline"}}
	drafts := t.TempDir()
	user := t.TempDir()
	testutil.NoError(t, os.MkdirAll(filepath.Join(user, "existing"), 0o755))
	testutil.NoError(t, os.WriteFile(filepath.Join(user, "existing", "SKILL.md"), []byte("---\nname: existing\ndescription: An existing skill\n---\nbody\n"), 0o600))
	s.SetLumi(f, LumiSkillDirs{User: user, Drafts: drafts})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	return s, f, taskDB, drafts
}

type lumiResp struct {
	OK     bool                   `json:"ok"`
	Speech string                 `json:"speech"`
	Error  string                 `json:"error"`
	Raw    map[string]interface{} `json:"-"`
}

func lumiCall(t *testing.T, s *Server, host, name, args string) lumiResp {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
	req := httptest.NewRequest(http.MethodPost, "http://"+host+"/mcp", bytes.NewReader(body2(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var resp Response
	testutil.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	text := toolText(t, &resp)
	var out lumiResp
	testutil.NoError(t, json.Unmarshal([]byte(text), &out))
	testutil.NoError(t, json.Unmarshal([]byte(text), &out.Raw))
	testutil.Equal(t, toolIsError(t, &resp), !out.OK)
	return out
}

func body2(s string) []byte { return []byte(s) }

func local(t *testing.T, s *Server, name, args string) lumiResp {
	return lumiCall(t, s, "127.0.0.1:7742", name, args)
}

func TestLumiToolsHiddenUntilWired(t *testing.T) {
	s := testServer()
	names := listedToolNames(t, s)
	for n := range lumiToolNames {
		testutil.False(t, names[n])
	}
	resp := doRequest(t, s, "tools/call", ToolCallParams{Name: "task_overview", Arguments: json.RawMessage(`{}`)})
	raw, _ := json.Marshal(resp)
	testutil.Contains(t, string(raw), "unknown tool")
	s.SetLumi(&fakeLumi{}, LumiSkillDirs{})
	names = listedToolNames(t, s)
	for n := range lumiToolNames {
		testutil.True(t, names[n])
	}
	s.SetLumi(nil, LumiSkillDirs{})
	testutil.False(t, listedToolNames(t, s)["task_overview"])
}

func TestLumiOverview(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	r := local(t, s, "task_overview", `{}`)
	testutil.True(t, r.OK)
	testutil.Contains(t, r.Speech, "3 live: 1 working, 1 idle, 1 need input.")
	testutil.Contains(t, r.Speech, "Waiting: add-search")
	rows := r.Raw["sessions"].([]interface{})
	testutil.Equal(t, len(rows), 3)
	first := rows[0].(map[string]interface{})
	testutil.Equal(t, first["name"].(string), "add-search")
	testutil.Equal(t, first["needs_input"].(bool), true)
	testutil.Equal(t, first["say"].(string), "add-search: needs input, under a minute.")

	f.prompt = &lumi.Prompt{ID: "p1", Kind: lumi.PromptPermission}
	r = local(t, s, "task_overview", `{"query":"fix login"}`)
	testutil.Equal(t, len(r.Raw["sessions"].([]interface{})), 1)
	r = local(t, s, "task_overview", `{"project":"web","include_finished":true}`)
	testutil.Equal(t, r.Raw["sessions"].([]interface{})[0].(map[string]interface{})["prompt_kind"].(string), "permission")
	r = local(t, s, "task_overview", `{"include_finished":true,"limit":2}`)
	testutil.Equal(t, len(r.Raw["sessions"].([]interface{})), 2)
	r = local(t, s, "task_overview", `{"query":"nonsense words"}`)
	testutil.Equal(t, r.Speech, "Nothing matches that name.")
	f.sessions = nil
	testutil.Equal(t, local(t, s, "task_overview", `{}`).Speech, "No sessions are running.")
}

func TestLumiResolveByNameAndID(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	f.source = "transcript"
	f.feed = lumi.Feed{Events: []lumi.Event{{Kind: lumi.KindAssistantText, Text: "Patching the handler now."}}}
	r := local(t, s, "task_activity", `{"name":"Fix Login"}`)
	testutil.True(t, r.OK)
	testutil.Equal(t, r.Raw["task_id"].(string), "abc123")
	testutil.Contains(t, r.Speech, "Patching the handler now")
	testutil.True(t, local(t, s, "task_activity", `{"id":"abc"}`).OK)
	testutil.Equal(t, local(t, s, "task_activity", `{"id":"abc123"}`).Raw["task_id"].(string), "abc123")
	testutil.Equal(t, local(t, s, "task_activity", `{}`).Error, "missing_target")
	testutil.Equal(t, local(t, s, "task_activity", `{"id":"nope"}`).Error, "not_found")
	testutil.Equal(t, local(t, s, "task_activity", `{"name":"unknown thing"}`).Error, "not_found")

	f.sessions = append(f.sessions, LumiSession{ID: "abc999", Name: "fix-login", Project: "web", Live: true})
	amb := local(t, s, "task_activity", `{"name":"fix login"}`)
	testutil.Equal(t, amb.Error, "ambiguous")
	testutil.Equal(t, len(amb.Raw["matches"].([]interface{})), 2)
	testutil.Equal(t, local(t, s, "task_activity", `{"name":"fix login","project":"web"}`).Raw["task_id"].(string), "abc999")
	testutil.Equal(t, local(t, s, "task_activity", `{"id":"abc"}`).Error, "ambiguous")
	testutil.Equal(t, local(t, s, "task_activity", `"x"`).Error, "bad_arguments")
}

func TestLumiActivityAndChanges(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	f.source, f.lines = "terminal", []string{"one", "two"}
	r := local(t, s, "task_activity", `{"id":"abc123","limit":3}`)
	testutil.Equal(t, r.Speech, "Latest output: two")
	f.lines = nil
	testutil.Equal(t, local(t, s, "task_activity", `{"id":"abc123"}`).Speech, "No clean activity feed for this backend.")
	f.actErr = errors.New("boom")
	testutil.Equal(t, local(t, s, "task_activity", `{"id":"abc123"}`).Error, "no_activity")

	f.changes = lumi.Changes{Additions: 5, Deletions: 1, Uncommitted: []lumi.FileChange{{Path: "a.go"}}}
	r = local(t, s, "task_changes", `{"id":"abc123"}`)
	testutil.Contains(t, r.Speech, "1 file changed, 5 added and 1 removed")
	f.chgErr = errors.New("x")
	testutil.Equal(t, local(t, s, "task_changes", `{"id":"abc123"}`).Error, "no_worktree")
}

func TestLumiSendInput(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	r := local(t, s, "task_send_input", `{"name":"fix login","text":"also add a test"}`)
	testutil.True(t, r.OK)
	testutil.Equal(t, r.Raw["state"].(string), "delivered")
	testutil.DeepEqual(t, f.sent, []string{"also add a test"})
	f.queued = true
	testutil.Equal(t, local(t, s, "task_send_input", `{"id":"abc123","text":"x"}`).Raw["state"].(string), "queued")
	f.sent = nil
	testutil.True(t, local(t, s, "task_send_input", `{"id":"abc123","key":"enter"}`).OK)
	testutil.DeepEqual(t, f.sent, []string{"", "<enter>"})

	f.sent = nil
	for want, args := range map[string]string{
		"not_live":          `{"id":"def456","text":"x"}`,
		"blocked_on_prompt": `{"id":"nnn111","text":"x"}`,
		"missing_text":      `{"id":"abc123"}`,
		"bad_arguments":     `{"id":"abc123","text":"x","key":"enter"}`,
		"bad_key":           `{"id":"abc123","key":"escape"}`,
		"bad_text#bang":     `{"id":"abc123","text":"!rm -rf ."}`,
		"bad_text#slash":    `{"id":"abc123","text":" /exit"}`,
		"bad_text":          `{"id":"abc123","text":"a\u001b[31mb"}`,
		"too_long":          `{"id":"abc123","text":"` + strings.Repeat("a", maxLumiText+1) + `"}`,
	} {
		r := local(t, s, "task_send_input", args)
		testutil.False(t, r.OK)
		testutil.Equal(t, r.Error, strings.Split(want, "#")[0])
	}
	testutil.Equal(t, len(f.sent), 0)
	// A loose name is fine for reads but not for a mutation.
	testutil.True(t, local(t, s, "task_activity", `{"name":"login"}`).OK)
	loose := local(t, s, "task_send_input", `{"name":"login","text":"x"}`)
	testutil.Equal(t, loose.Error, "name_too_loose")
	testutil.Equal(t, len(f.sent), 0)
	f.sendErr = errors.New("x")
	testutil.Equal(t, local(t, s, "task_send_input", `{"id":"abc123","text":"x"}`).Error, "send_failed")
}

func TestLumiMutationsRefuseNonLoopbackCallers(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	for name, args := range map[string]string{
		"task_send_input":      `{"id":"abc123","text":"x"}`,
		"task_answer_prompt":   `{"id":"nnn111","option":"approve"}`,
		"task_pr_open":         `{"id":"abc123"}`,
		"task_pr_merge":        `{"id":"abc123","confirm":true}`,
		"task_start":           `{"project":"myapp","prompt":"p"}`,
		"skill_save_from_task": `{"id":"abc123","skill_name":"x","description":"d","body":"b"}`,
	} {
		r := lumiCall(t, s, "example.com", name, args)
		testutil.Equal(t, r.Error, "not_local")
	}
	// A rebinding page on a loopback host still carries a foreign Origin.
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_send_input","arguments":{"id":"abc123","text":"x"}}}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7742/mcp", strings.NewReader(body))
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	testutil.Contains(t, w.Body.String(), "not_local")
	testutil.Equal(t, len(f.sent), 0)
	// Reads stay open like task_list.
	testutil.True(t, lumiCall(t, s, "example.com", "task_overview", `{}`).OK)
}

func TestLumiPendingPromptsAndAnswer(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	f.prompt = &lumi.Prompt{ID: "p1", Kind: lumi.PromptPermission, Question: "Allow Bash: rm -rf build?", Risk: lumi.RiskDestructive, RiskReason: "deletes files"}
	all := local(t, s, "task_pending_prompts", `{}`)
	testutil.Equal(t, all.Speech, "1 waiting: add-search.")
	testutil.Equal(t, len(all.Raw["pending_prompts"].([]interface{})), 1)
	one := local(t, s, "task_pending_prompts", `{"name":"add search"}`)
	testutil.Contains(t, one.Speech, "This looks destructive: deletes files.")
	f.prompt = nil
	testutil.Equal(t, local(t, s, "task_pending_prompts", `{"name":"add search"}`).Speech, "add-search isn't waiting on anything.")
	testutil.Equal(t, local(t, s, "task_pending_prompts", `{}`).Speech, "Nothing is waiting on you.")
	testutil.Contains(t, local(t, s, "task_pending_prompts", `{"id":"def456"}`).Speech, "isn't running")

	f.answer = LumiAnswerResult{Chosen: "Yes"}
	r := local(t, s, "task_answer_prompt", `{"id":"nnn111","option":"approve","prompt_id":"p1","confirmed_by_user":true}`)
	testutil.True(t, r.OK)
	testutil.Equal(t, r.Speech, "Answered Yes for add-search.")
	testutil.Equal(t, f.answeredID, "p1")
	testutil.True(t, f.answered[0].ConfirmedByUser)
	f.answer.StillWaiting = true
	testutil.Contains(t, local(t, s, "task_answer_prompt", `{"id":"nnn111","option":"1","prompt_id":"p1"}`).Speech, "still looks blocked")

	f.answerErr = &lumi.ErrNeedsConfirm{Reason: "deletes files"}
	r = local(t, s, "task_answer_prompt", `{"id":"nnn111","option":"approve","prompt_id":"p1"}`)
	testutil.Equal(t, r.Error, "needs_confirm")
	testutil.Equal(t, r.Raw["risk_reason"].(string), "deletes files")
	f.answerErr = errors.New("that prompt has changed")
	r = local(t, s, "task_answer_prompt", `{"id":"nnn111","option":"1","prompt_id":"p1"}`)
	testutil.Equal(t, r.Error, "answer_failed")
	testutil.Equal(t, local(t, s, "task_answer_prompt", `{"id":"nnn111","option":"1"}`).Error, "missing_prompt_id")
	testutil.Equal(t, local(t, s, "task_answer_prompt", `{"id":"def456","option":"1","prompt_id":"p"}`).Error, "not_live")
}

func TestLumiPullRequests(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	f.pr = LumiPR{Exists: true, Number: 7, State: "open", CI: "failing", Review: "approved", Failing: []string{"lint"}}
	r := local(t, s, "task_pr_status", `{"id":"abc123"}`)
	testutil.Equal(t, r.Speech, "fix-login: pull request 7 is open, CI failing, review approved. Failing: lint.")
	f.pr = LumiPR{}
	testutil.Equal(t, local(t, s, "task_pr_status", `{"id":"abc123"}`).Speech, "fix-login has no pull request.")
	f.prErr = errors.New("GitHub isn't reachable")
	testutil.Equal(t, local(t, s, "task_pr_status", `{"id":"abc123"}`).Error, "pr_failed")
	f.prErr = nil

	f.pr = LumiPR{Exists: true, Number: 8, State: "open", Draft: true, CI: "passing", Review: "none"}
	r = local(t, s, "task_pr_open", `{"id":"abc123","title":"T","draft":true,"method":"gh"}`)
	testutil.True(t, r.OK)
	testutil.Equal(t, f.opened.Title, "T")
	testutil.True(t, f.opened.Draft)
	f.pr = LumiPR{Source: "requested"}
	testutil.Equal(t, local(t, s, "task_pr_open", `{"id":"abc123","method":"skill"}`).Speech, "Asked fix-login to open the pull request.")
	testutil.Equal(t, local(t, s, "task_pr_open", `{"id":"abc123","method":"x"}`).Error, "bad_method")
	f.prErr = errors.New("no commits")
	testutil.Equal(t, local(t, s, "task_pr_open", `{"id":"abc123"}`).Error, "pr_failed")
	f.prErr = nil

	f.merged = ""
	testutil.Equal(t, local(t, s, "task_pr_merge", `{"id":"abc123"}`).Error, "needs_confirm")
	testutil.Equal(t, local(t, s, "task_pr_merge", `{"id":"abc123","confirm":false}`).Error, "needs_confirm")
	testutil.Equal(t, f.merged, "")
	testutil.Equal(t, local(t, s, "task_pr_merge", `{"id":"abc123","confirm":true,"method":"x"}`).Error, "bad_method")
	f.pr = LumiPR{Exists: true, Number: 9, State: "merged"}
	r = local(t, s, "task_pr_merge", `{"id":"abc123","confirm":true,"method":"rebase"}`)
	testutil.Equal(t, r.Speech, "Merged fix-login.")
	testutil.Equal(t, f.merged, "rebase")
	f.prErr = errors.New("CI is failing")
	testutil.Equal(t, local(t, s, "task_pr_merge", `{"id":"abc123","confirm":true}`).Error, "merge_refused")
}

func TestLumiProjectsAndStart(t *testing.T) {
	s, _, taskDB, _ := lumiServer(t)
	r := local(t, s, "argus_projects", `{}`)
	testutil.Equal(t, r.Speech, "3 projects: myapp, web, data pipeline.")
	testutil.True(t, len(r.Raw["model_aliases"].([]interface{})) > 3)

	r = local(t, s, "task_start", `{"project":"data pipeline","prompt":"Add retries to the loader","model":"Opus"}`)
	testutil.True(t, r.OK)
	testutil.Equal(t, r.Raw["created"].(bool), true)
	task := r.Raw["task"].(map[string]interface{})
	testutil.Equal(t, task["project"].(string), "data-pipeline")
	testutil.Equal(t, task["model"].(string), "opus")
	testutil.Equal(t, task["name"].(string), "Add-retries-to-the-loader")

	// Same name again returns the existing task and starts nothing.
	before := len(taskDB.tasks)
	r = local(t, s, "task_start", `{"project":"myapp","prompt":"anything","name":"fix login"}`)
	testutil.True(t, r.OK)
	testutil.Equal(t, len(taskDB.tasks), before+0)
	r = local(t, s, "task_start", `{"project":"myapp","prompt":"anything","name":"fix-login"}`)
	testutil.Equal(t, r.Raw["created"].(bool), false)
	testutil.Equal(t, r.Raw["task"].(map[string]interface{})["id"].(string), "abc123")
	testutil.Contains(t, r.Speech, "already exists")
	testutil.Equal(t, len(taskDB.tasks), before)

	r = local(t, s, "task_start", `{"project":"myapp","prompt":"p","name":"zz","model":"gpt-6.2"}`)
	testutil.Contains(t, r.Raw["model_note"].(string), "unrecognized")
	testutil.Equal(t, local(t, s, "task_start", `{"project":"nowhere","prompt":"p"}`).Error, "unknown_project")
	testutil.Equal(t, local(t, s, "task_start", `{"project":"","prompt":"p"}`).Error, "missing_fields")
	s2, _, _, _ := lumiServer(t)
	s2.taskDB = nil
	s2.createTask = nil
	testutil.Equal(t, local(t, s2, "task_start", `{"project":"myapp","prompt":"p"}`).Error, "unavailable")
}

func TestLumiStartAmbiguousProject(t *testing.T) {
	s, f, _, _ := lumiServer(t)
	f.projects = []string{"app-web", "app-api"}
	r := local(t, s, "task_start", `{"project":"app","prompt":"p"}`)
	testutil.Equal(t, r.Error, "ambiguous_project")
}

func TestLumiSkills(t *testing.T) {
	s, _, taskDB, drafts := lumiServer(t)
	r := local(t, s, "skill_list", `{"query":"existing"}`)
	testutil.Equal(t, r.Speech, "2 skills: argus-schedule, existing.")
	rows := local(t, s, "skill_list", `{}`).Raw["skills"].([]interface{})
	sources := map[string]bool{}
	for _, row := range rows {
		sources[row.(map[string]interface{})["source"].(string)] = true
	}
	testutil.True(t, sources["builtin"] && sources["user"])
	testutil.Equal(t, local(t, s, "skill_list", `{"query":"zzzqqq"}`).Speech, "No skills match.")

	rd := local(t, s, "skill_read", `{"name":"existing"}`)
	testutil.Equal(t, rd.Raw["source"].(string), "user")
	testutil.Contains(t, rd.Raw["content"].(string), "An existing skill")
	testutil.Equal(t, local(t, s, "skill_read", `{"name":"argus-schedule"}`).Raw["source"].(string), "builtin")
	testutil.Equal(t, local(t, s, "skill_read", `{"name":"../etc/passwd"}`).Error, "bad_name")
	testutil.Equal(t, local(t, s, "skill_read", `{"name":"missing"}`).Error, "not_found")

	taskDB.tasks[0].Result = "Run make pre-pr before every push."
	sv := local(t, s, "skill_save_from_task", `{"id":"abc123","skill_name":"pre-pr-habit","description":"Run the gate first."}`)
	testutil.True(t, sv.OK)
	b, err := os.ReadFile(filepath.Join(drafts, "pre-pr-habit", "SKILL.md"))
	testutil.NoError(t, err)
	testutil.Contains(t, string(b), "name: pre-pr-habit")
	testutil.Contains(t, string(b), "Run make pre-pr before every push.")
	testutil.Equal(t, local(t, s, "skill_read", `{"name":"pre-pr-habit"}`).Raw["source"].(string), "draft")

	for want, args := range map[string]string{ //nolint:gosec // fake token assembled at runtime
		"exists":          `{"id":"abc123","skill_name":"pre-pr-habit","description":"d","body":"b"}`,
		"bad_name":        `{"id":"abc123","skill_name":"Bad Name","description":"d","body":"b"}`,
		"bad_description": `{"id":"abc123","skill_name":"ok-name","description":" ","body":"b"}`,
		"credential":      `{"id":"abc123","skill_name":"leaky","description":"d","body":"key ` + "AKI" + "A" + `ABCDEFGHIJKLMNOP"}`,
		"no_body":         `{"id":"def456","skill_name":"empty-one","description":"d"}`,
		"credential#ntn":  `{"id":"abc123","skill_name":"leaky2","description":"d","body":"` + "nt" + "n_" + `abcdefghijklmnopqrstuvwx"}`,
	} {
		testutil.Equal(t, local(t, s, "skill_save_from_task", args).Error, strings.Split(want, "#")[0])
	}
	// Nothing leaked into drafts from the refusals, and the builtin name is protected.
	_, err = os.Stat(filepath.Join(drafts, "leaky"))
	testutil.True(t, os.IsNotExist(err))
	testutil.Equal(t, local(t, s, "skill_save_from_task", `{"id":"abc123","skill_name":"argus-schedule","description":"d","body":"b"}`).Error, "exists")
	s.SetLumi(&fakeLumi{sessions: lumiSessions()}, LumiSkillDirs{})
	testutil.Equal(t, local(t, s, "skill_save_from_task", `{"id":"abc123","skill_name":"ok-name","description":"d","body":"b"}`).Error, "unavailable")
}

func TestSpokenDurationAndStates(t *testing.T) {
	for sec, want := range map[int64]string{30: "under a minute", 600: "10 minutes", 7200: "2 hours", 4 * 86400: "4 days"} {
		testutil.Equal(t, spokenDuration(sec), want)
	}
	testutil.Equal(t, sessionState(LumiSession{Status: "complete"}), "complete")
	_ = model.StatusComplete
}

func TestLumiSendTagsAgentCallers(t *testing.T) {
	s := testServer()
	f := &fakeLumi{sessions: []LumiSession{{ID: "abc123", Name: "fix-login", Live: true}}}
	s.SetLumi(f, LumiSkillDirs{})
	send := func(query string) string {
		t.Helper()
		f.sentFrom = "unset"
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_send_input","arguments":{"id":"abc123","text":"go"}}}`
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7742/mcp"+query, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		s.ServeHTTP(httptest.NewRecorder(), req)
		return f.sentFrom
	}
	testutil.Equal(t, send("?agent=task9"), "task9")
	// A caller with no tag relays the person (voice).
	testutil.Equal(t, send(""), "")
}

func TestTaskCreateMarksAgentWrittenPrompts(t *testing.T) {
	for query, want := range map[string]string{"?agent=task9": "[argus] build it", "": "build it"} {
		s, tasks, _ := testServerWithTasks()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_create","arguments":{"name":"n","project":"p","prompt":"build it"}}}`
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7742/mcp"+query, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		s.ServeHTTP(httptest.NewRecorder(), req)
		created := tasks.tasks[len(tasks.tasks)-1]
		testutil.Equal(t, created.Prompt, want)
		testutil.Equal(t, created.Name, "n")
	}
}
