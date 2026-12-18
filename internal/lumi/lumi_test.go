package lumi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

const (
	tUserHello   = `{"type":"user","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"fix the login bug"}}`
	tAsstEdit    = `{"type":"assistant","timestamp":"2026-01-01T00:00:01Z","message":{"content":[{"type":"text","text":"I will patch auth.go.\u001b[31m now"},{"type":"tool_use","id":"e1","name":"Edit","input":{"file_path":"/w/auth.go"}}]}}`
	tAsstTest    = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"go test ./...","description":"run tests"}}]}}`
	tResultFail  = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b1","content":"--- FAIL: TestX\nFAIL","is_error":true}]}}`
	tResultOK    = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b1","content":[{"type":"text","text":"ok  \tpkg\t0.1s"}]}]}}`
	tResultEdit  = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"e1","content":"updated"}]}}`
	tReminder    = `{"type":"user","message":{"content":"<system-reminder>noise</system-reminder>"}}`
	tSidechain   = `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"hidden"}]}}`
	tAskPending  = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"q1","name":"AskUserQuestion","input":{"questions":[{"question":"Which DB?","header":"DB","options":[{"label":"Postgres","description":"relational"},{"label":"Delete old data","description":"x"},{"label":"Type something."}]}]}}]}}`
	tPlanPending = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"p1","name":"ExitPlanMode","input":{"plan":"1. do it"}}]}}`
	tBashPending = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"x1","name":"Bash","input":{"command":"rm -rf build"}}]}}`
)

func feed(t *testing.T, limit int, lines ...string) Feed {
	t.Helper()
	f, err := BuildFeed(strings.NewReader(strings.Join(lines, "\n")+"\n"), limit)
	testutil.NoError(t, err)
	return f
}

func TestBuildFeed_EventsFilesAndOutcome(t *testing.T) {
	f := feed(t, 0, tUserHello, tReminder, tSidechain, tAsstEdit, tResultEdit, tAsstTest, tResultFail)
	kinds := []string{}
	for _, e := range f.Events {
		kinds = append(kinds, e.Kind)
	}
	testutil.Equal(t, strings.Join(kinds, ","), "user_message,assistant_text,tool_call,tool_result,tool_call,tool_result")
	testutil.Equal(t, f.Events[1].Text, "I will patch auth.go. now")
	testutil.DeepEqual(t, f.FilesChanged, []string{"/w/auth.go"})
	last := f.Events[len(f.Events)-1]
	testutil.Equal(t, last.Outcome, "tests_failed")
	testutil.True(t, last.IsError)
	testutil.Equal(t, f.Events[4].Text, "Bash: run tests")
	testutil.Contains(t, f.Speak(), "tests failed")
}

func TestBuildFeed_PassAndLimit(t *testing.T) {
	f := feed(t, 2, tUserHello, tAsstTest, tResultOK)
	testutil.Equal(t, len(f.Events), 2)
	testutil.Equal(t, f.Events[1].Outcome, "tests_passed")
	testutil.Equal(t, f.LastAt, f.Events[1].At)
	testutil.Equal(t, len(feed(t, 999, tUserHello).Events), 1)
}

func TestFeedFromFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	testutil.NoError(t, os.WriteFile(p, []byte(tUserHello+"\n"+tAsstEdit+"\n"), 0o600))
	f, err := FeedFromFile(p, 5)
	testutil.NoError(t, err)
	testutil.Equal(t, len(f.Events), 3)
	_, err = FeedFromFile(filepath.Join(t.TempDir(), "missing"), 5)
	testutil.Error(t, err)
}

func TestFeedSpeakEmptyAndToolSummaries(t *testing.T) {
	testutil.Equal(t, Feed{}.Speak(), "No activity yet.")
	for name, in := range map[string]string{
		"Read": `{"file_path":"/a"}`, "Grep": `{"pattern":"x"}`, "WebFetch": `{"url":"http://u"}`,
		"WebSearch": `{"query":"q"}`, "Task": `{"description":"d"}`, "Other": `{}`, "NotebookEdit": `{"notebook_path":"/n"}`,
	} {
		text, _ := ToolSummary(name, []byte(in))
		testutil.True(t, text != "")
	}
	_, files := ToolSummary("Write", []byte(`{"file_path":"/w/x"}`))
	testutil.DeepEqual(t, files, []string{"/w/x"})
}

func TestCleanOutputLines(t *testing.T) {
	raw := []byte("\x1b[2K\x1b[1Ghello\r\n\r\n\x1b[31mworld\x1b[0m\r\nlast line\r\n")
	got := CleanOutputLines(raw, 2)
	testutil.DeepEqual(t, got, []string{"world", "last line"})
	testutil.Equal(t, len(CleanOutputLines(nil, 0)), 0)
}

func scan(t *testing.T, lines ...string) Scan {
	t.Helper()
	s, err := ScanPending(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	testutil.NoError(t, err)
	return s
}

func TestScanPending_QuestionPlanSubject(t *testing.T) {
	s := scan(t, tUserHello, tAskPending)
	testutil.NotNil(t, s.Question)
	testutil.Equal(t, s.Question.Kind, PromptQuestion)
	testutil.Equal(t, s.Question.Question, "Which DB?")
	testutil.Equal(t, len(s.Question.Options), 3)
	testutil.Equal(t, s.Question.Risk, RiskDestructive)
	testutil.True(t, s.Question.Options[1].Risky)
	testutil.Equal(t, len(s.Subjects), 0)

	p := scan(t, tPlanPending).Question
	testutil.Equal(t, p.Kind, PromptPlan)
	testutil.Contains(t, p.Detail, "do it")

	b := scan(t, tBashPending)
	testutil.Nil(t, b.Question)
	testutil.Equal(t, b.Subjects[0].Name, "Bash")
	perm := PermissionPrompt(b.Subjects)
	testutil.Equal(t, perm.Risk, RiskDestructive)
	testutil.Equal(t, perm.ID, PromptID("x1"))
}

func TestScanPending_AnsweredAndInterrupted(t *testing.T) {
	answered := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"q1","content":"Postgres"}]}}`
	testutil.Nil(t, scan(t, tAskPending, answered).Question)
	interrupted := `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`
	s := scan(t, tAskPending, tBashPending, interrupted)
	testutil.Nil(t, s.Question)
	testutil.Equal(t, len(s.Subjects), 0)
	f := filepath.Join(t.TempDir(), "t.jsonl")
	testutil.NoError(t, os.WriteFile(f, []byte(tAskPending+"\n"), 0o600))
	fs, err := ScanFile(f)
	testutil.NoError(t, err)
	testutil.NotNil(t, fs.Question)
	_, err = ScanFile(filepath.Join(t.TempDir(), "nope"))
	testutil.Error(t, err)
}

func TestParseScreenOptions(t *testing.T) {
	screen := "old\n 1. stale\n\x1b[1m Do you want to proceed?\x1b[0m\n❯ 1. Yes\n  2. Yes, and don't ask again for rm\n  3. No, and tell Claude\n"
	opts := ParseScreenOptions(screen)
	testutil.Equal(t, len(opts), 3)
	testutil.Equal(t, opts[0].Label, "Yes")
	testutil.Equal(t, opts[2].Index, 3)
	testutil.Equal(t, len(ParseScreenOptions("nothing here")), 0)
	testutil.Equal(t, len(ParseScreenOptions("2. orphan\n3. more")), 0)
}

func TestPlanAnswer(t *testing.T) {
	perm := &Prompt{Kind: PromptPermission, Risk: RiskNone, Options: []Option{
		{Index: 1, Label: "Yes"}, {Index: 2, Label: "Yes, and don't ask again"}, {Index: 3, Label: "No"}}}
	steps, label, err := PlanAnswer(perm, Answer{Option: "Approve"})
	testutil.NoError(t, err)
	testutil.Equal(t, steps[0].Data, "1")
	testutil.Equal(t, label, "Yes")
	steps, _, err = PlanAnswer(perm, Answer{Option: "deny"})
	testutil.NoError(t, err)
	testutil.Equal(t, steps[0].Data, "\x1b")
	steps, _, err = PlanAnswer(&Prompt{Kind: PromptPermission, Risk: RiskNone}, Answer{Option: "yes"})
	testutil.NoError(t, err)
	testutil.Equal(t, steps[0].Data, "1")

	risky := &Prompt{Kind: PromptPermission, Risk: RiskDestructive, RiskReason: "deletes files"}
	_, _, err = PlanAnswer(risky, Answer{Option: "approve"})
	var nc *ErrNeedsConfirm
	testutil.True(t, errors.As(err, &nc))
	testutil.Contains(t, err.Error(), "deletes files")
	_, _, err = PlanAnswer(risky, Answer{Option: "approve", ConfirmedByUser: true})
	testutil.NoError(t, err)
	_, _, err = PlanAnswer(risky, Answer{Option: "deny"})
	testutil.NoError(t, err)

	plan := &Prompt{Kind: PromptPlan, Risk: RiskNone, Options: []Option{
		{Index: 1, Label: "Yes, clear context and auto-accept edits"}, {Index: 2, Label: "Yes, manually approve edits"}, {Index: 3, Label: "No, keep planning"}}}
	steps, _, err = PlanAnswer(plan, Answer{Option: "approve"})
	testutil.NoError(t, err)
	testutil.Equal(t, steps[0].Data, "2")
	_, _, err = PlanAnswer(&Prompt{Kind: PromptPlan}, Answer{Option: "approve"})
	testutil.Error(t, err)
}

func TestPlanAnswer_QuestionOptionsAndText(t *testing.T) {
	q := &Prompt{Kind: PromptQuestion, Risk: RiskDestructive, RiskReason: "r", Questions: 1, Options: []Option{
		{Index: 1, Label: "Postgres"}, {Index: 2, Label: "Delete old data", Risky: true}, {Index: 3, Label: "Type something."}}}
	steps, label, err := PlanAnswer(q, Answer{Option: "postgres"})
	testutil.NoError(t, err)
	testutil.Equal(t, steps[0].Data+label, "1Postgres")
	_, _, err = PlanAnswer(q, Answer{Option: "2"})
	testutil.Error(t, err)
	_, _, err = PlanAnswer(q, Answer{Option: "2", ConfirmedByUser: true})
	testutil.NoError(t, err)
	_, _, err = PlanAnswer(q, Answer{Option: "9"})
	testutil.Error(t, err)

	steps, _, err = PlanAnswer(q, Answer{Text: "use sqlite", ConfirmedByUser: true})
	testutil.NoError(t, err)
	testutil.Equal(t, len(steps), 3)
	testutil.Equal(t, steps[2].Data, "\r")
	_, _, err = PlanAnswer(q, Answer{Text: "use sqlite"})
	testutil.Error(t, err)
	for _, bad := range []Answer{{}, {Option: "1", Text: "x"}, {Text: "a\nb"}, {Text: "a\x1bb"}} {
		_, _, err = PlanAnswer(q, bad)
		testutil.Error(t, err)
	}
	_, _, err = PlanAnswer(&Prompt{Kind: PromptQuestion, Questions: 1, Options: []Option{{Index: 1, Label: "A"}}}, Answer{Text: "x"})
	testutil.Error(t, err)
	_, _, err = PlanAnswer(&Prompt{Kind: PromptPermission}, Answer{Text: "x"})
	testutil.Error(t, err)
	_, _, err = PlanAnswer(&Prompt{Kind: PromptQuestion, Questions: 2}, Answer{Option: "1"})
	testutil.Error(t, err)
	_, _, err = PlanAnswer(nil, Answer{Option: "1"})
	testutil.Error(t, err)
}

func TestDestructive(t *testing.T) {
	for _, cmd := range []string{
		"rm -rf /tmp/x", "git push --force origin x", "git push origin :old", "git reset --hard HEAD~1",
		"gh pr merge 12", "git merge main", "psql -c 'DROP TABLE users'", "curl -X POST http://x", "kubectl delete pod a",
		"npm publish", "find . -name x -delete",
	} {
		testutil.True(t, DestructiveTool("Bash", cmd, cmd) != "")
	}
	for _, cmd := range []string{
		"/bin/rm -rf x", "(rm -rf x)", "$(rm -rf x)", "`rm x`", "git -C . push --force origin main", "git -c a=b push -f",
		"git push origin feature", "git push --mirror", "gh api -X DELETE repos/a/b", "bash -c 'rm -rf x'", "xargs -a f rm",
		"git tag -d v1", "git stash drop", "truncate -s0 f", "mv a /dev/null", "echo hi > important.txt", "dd if=/dev/zero of=x",
		"chmod -R 777 .", "FOO=1 rm x", `\rm -rf x`, "ls && rm x", "sed -i s/a/b/ f", "", "python -c 'import shutil'",
	} {
		testutil.True(t, DestructiveTool("Bash", cmd, cmd) != "")
	}
	for _, cmd := range []string{"go test ./...", "ls -la", "git status", "git -C /w diff --stat", "make pre-pr 2>&1", "git add a.go && git commit -m x", "cat f | grep x"} {
		testutil.Equal(t, DestructiveTool("Bash", cmd, cmd), "")
	}
	testutil.True(t, DestructiveTool("mcp__slack__send_message", "", "") != "")
	testutil.True(t, DestructiveTool("mcp__argus__task_stop", "", "") != "")
	testutil.True(t, DestructiveTool("mcp__x__share_file", "", "") != "")
	testutil.True(t, DestructiveTool("SomethingNew", "", "") != "")
	testutil.Equal(t, DestructiveTool("mcp__argus__task_list", "", ""), "")
	testutil.Equal(t, DestructiveTool("Edit", "", ""), "")
	testutil.True(t, DestructiveText("Force push now") != "")
	testutil.Equal(t, DestructiveText("Use Postgres"), "")
}

func TestFindByNameAndModel(t *testing.T) {
	cands := []Candidate{
		{ID: "1", Name: "fix-login-bug", Project: "web"},
		{ID: "2", Name: "fix-login-bug", Project: "api"},
		{ID: "3", Name: "Add billing page", Project: "web"},
		{ID: "4", Name: "billing", Project: "web"},
	}
	ms := FindByName("Fix login bug", "", cands)
	testutil.Equal(t, len(ms), 2)
	_, ok := Best(ms)
	testutil.False(t, ok)
	m, ok := Best(FindByName("fix login", "api", cands))
	testutil.True(t, ok)
	testutil.Equal(t, m.ID, "2")
	m, ok = Best(FindByName("billing", "", cands))
	testutil.True(t, ok)
	testutil.Equal(t, m.ID, "4")
	m, ok = Best(FindByName("billing page", "", cands))
	testutil.True(t, ok)
	testutil.Equal(t, m.ID, "3")
	testutil.Equal(t, len(FindByName("", "", cands)), 0)
	testutil.Equal(t, len(FindByName("zzz", "", cands)), 0)
	_, ok = Best(nil)
	testutil.False(t, ok)

	got, known := ResolveModel(" Opus ")
	testutil.True(t, known)
	testutil.Equal(t, got, "opus")
	got, known = ResolveModel("sonnet 5.5")
	testutil.True(t, known)
	testutil.Equal(t, got, "claude-sonnet-5-5")
	for _, in := range []string{"mythos", "Mythos 5.1", "mythos five", "claude-mythos-5-1"} {
		got, known = ResolveModel(in)
		testutil.True(t, known)
		if in == "mythos" {
			testutil.Equal(t, got, "mythos")
		} else {
			testutil.Equal(t, got, "claude-mythos-5-1")
		}
	}
	got, known = ResolveModel("gpt-6.2")
	testutil.False(t, known)
	testutil.Equal(t, got, "gpt-6.2")
	got, known = ResolveModel("")
	testutil.True(t, known)
	testutil.Equal(t, got, "")
	testutil.True(t, len(ModelAliases()) > 3)
}

func fakeGit(files map[string]string) GitRunner {
	return func(_ context.Context, _ string, args ...string) (string, error) {
		out, ok := files[strings.Join(args, " ")]
		if !ok {
			return "", errors.New("unknown")
		}
		return out, nil
	}
}

func TestWorktreeChanges(t *testing.T) {
	run := fakeGit(map[string]string{
		"status --porcelain":           " M a.go\n?? b.txt\nR  old -> new.go\n",
		"diff --numstat HEAD":          "3\t1\ta.go\n",
		"rev-parse --verify --quiet m": "",
		"rev-list --count m..HEAD":     "2\n",
		"diff --numstat m...HEAD":      "10\t2\tc.go\n",
	})
	c, err := WorktreeChanges(context.Background(), run, "/w", "br", "m")
	testutil.NoError(t, err)
	testutil.Equal(t, c.Base, "m")
	testutil.Equal(t, c.Commits, 2)
	testutil.Equal(t, c.Additions, 13)
	testutil.Equal(t, len(c.Uncommitted), 3)
	testutil.Equal(t, c.Uncommitted[2].Path, "new.go")
	testutil.Contains(t, c.Speak(), "2 commits ahead of m")

	_, err = WorktreeChanges(context.Background(), fakeGit(nil), "/w", "", "")
	testutil.Error(t, err)
	c, err = WorktreeChanges(context.Background(), fakeGit(map[string]string{"status --porcelain": ""}), "/w", "", "")
	testutil.NoError(t, err)
	testutil.Equal(t, c.Speak(), "No changes yet.")
	testutil.Equal(t, c.Base, "")
	_, _ = ExecGit(context.Background(), t.TempDir(), "status")
}

func TestPermissionPrompt_WorstOfAllPendingCalls(t *testing.T) {
	two := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"rm -rf ~/work"}},{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"echo hi"}}]}}`
	s := scan(t, two)
	testutil.Equal(t, len(s.Subjects), 2)
	testutil.Equal(t, s.Subjects[0].ID, "t1")
	p := PermissionPrompt(s.Subjects)
	testutil.Equal(t, p.Risk, RiskDestructive)
	testutil.Contains(t, p.Detail, "1 more pending")
	_, _, err := PlanAnswer(p, Answer{Option: "approve"})
	var nc *ErrNeedsConfirm
	testutil.True(t, errors.As(err, &nc))
}

func TestUnknownPromptFailsClosed(t *testing.T) {
	p := UnknownPrompt("x")
	p.Options = []Option{{Index: 1, Label: "Yes"}, {Index: 2, Label: "No"}}
	_, _, err := PlanAnswer(p, Answer{Option: "1"})
	var nc *ErrNeedsConfirm
	testutil.True(t, errors.As(err, &nc))
	_, _, err = PlanAnswer(p, Answer{Option: "1", ConfirmedByUser: true})
	testutil.NoError(t, err)
	for _, opt := range []string{"yes", "approve"} {
		_, _, err = PlanAnswer(p, Answer{Option: opt})
		testutil.Error(t, err)
	}
	_, _, err = PlanAnswer(p, Answer{Option: "deny"})
	testutil.NoError(t, err)
}
