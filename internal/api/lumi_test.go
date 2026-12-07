package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/lumi"
	"github.com/argus-foundry/argus/internal/mcp"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

type lumiSess struct {
	voiceSess
	writes []string
}

func (s *lumiSess) WriteInput(p []byte, o agentview.InputOrigin) (int, error) {
	s.writes = append(s.writes, string(p))
	return s.voiceSess.WriteInput(p, o)
}

func (s *lumiSess) RecentOutputTailWithTotal(int) ([]byte, uint64) {
	return s.tail, uint64(len(s.tail))
}

type lumiFixture struct {
	srv  *Server
	d    *db.DB
	run  *voiceRun
	sess *lumiSess
	be   apiLumi
	task *model.Task
}

func newLumiFixture(t *testing.T) *lumiFixture {
	t.Helper()
	srv, d := testServer(t)
	task := &model.Task{
		Name: "fix-login", Project: "myapp", Status: model.StatusInProgress, Branch: "argus/fix-login",
		Worktree: t.TempDir(), StartedAt: time.Now().Add(-10 * time.Minute),
	}
	testutil.NoError(t, d.Add(task))
	sess := &lumiSess{}
	run := &voiceRun{Runner: agent.NewRunner(nil), sess: sess, running: []string{task.ID}}
	srv.runner = run
	lumiSleep = func(context.Context, time.Duration) error { return nil }
	t.Cleanup(func() { lumiSleep = sleepCtx; lumiTranscriptPath = agent.ClaudeTranscriptPath })
	return &lumiFixture{srv: srv, d: d, run: run, sess: sess, be: apiLumi{s: srv, voice: apiVoice{s: srv}}, task: task}
}

func writeTranscript(t *testing.T, lines ...string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.jsonl")
	testutil.NoError(t, os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	lumiTranscriptPath = func(*model.Task, config.Config) (string, error) { return p, nil }
}

const (
	askLine  = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"q1","name":"AskUserQuestion","input":{"questions":[{"question":"Which DB?","options":[{"label":"Postgres"},{"label":"SQLite"},{"label":"Type something."}]}]}}]}}`
	bashLine = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"rm -rf build"}}]}}`
	editLine = `{"type":"assistant","message":{"content":[{"type":"text","text":"Patching."},{"type":"tool_use","id":"e1","name":"Edit","input":{"file_path":"/w/a.go"}}]}}`
)

func TestLumiSessionsAndProjects(t *testing.T) {
	f := newLumiFixture(t)
	other := &model.Task{Name: "old", Project: "web", Status: model.StatusComplete, Archived: true}
	testutil.NoError(t, f.d.Add(other))
	testutil.NoError(t, f.d.SetProject("web", config.Project{Path: t.TempDir()}))
	testutil.NoError(t, f.d.SetProject("api", config.Project{Path: t.TempDir()}))
	f.run.needs = []string{f.task.ID}

	got, err := f.be.Sessions(context.Background())
	testutil.NoError(t, err)
	testutil.Equal(t, len(got), 1)
	testutil.True(t, got[0].Live && got[0].NeedsInput && !got[0].Idle)
	testutil.True(t, got[0].ElapsedSeconds >= 590)

	f.run.needs, f.run.idle = nil, []string{f.task.ID}
	got, _ = f.be.Sessions(context.Background())
	testutil.True(t, got[0].Idle && !got[0].NeedsInput)

	f.run.sess = nil
	got, _ = f.be.Sessions(context.Background())
	testutil.False(t, got[0].Live)

	names, err := f.be.Projects(context.Background())
	testutil.NoError(t, err)
	testutil.Equal(t, strings.Join(names, ","), "api,web")
}

func TestLumiActivityTranscriptAndTerminalFallback(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()
	writeTranscript(t, editLine)
	feed, src, _, err := f.be.Activity(ctx, f.task.ID, 5)
	testutil.NoError(t, err)
	testutil.Equal(t, src, "transcript")
	testutil.DeepEqual(t, feed.FilesChanged, []string{"/w/a.go"})

	lumiTranscriptPath = func(*model.Task, config.Config) (string, error) { return "", nil }
	f.sess.tail = []byte("\x1b[2Khello\r\nworld\r\n")
	_, src, lines, err := f.be.Activity(ctx, f.task.ID, 5)
	testutil.NoError(t, err)
	testutil.Equal(t, src, "terminal")
	testutil.DeepEqual(t, lines, []string{"hello", "world"})

	_, _, _, err = f.be.Activity(ctx, "missing", 5)
	testutil.Error(t, err)
}

func TestLumiChanges(t *testing.T) {
	f := newLumiFixture(t)
	lumiGit = func(_ context.Context, _ string, args ...string) (string, error) {
		if args[0] == "status" {
			return " M a.go\n", nil
		}
		return "", errors.New("n/a")
	}
	t.Cleanup(func() { lumiGit = lumi.ExecGit })
	c, err := f.be.Changes(context.Background(), f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(c.Uncommitted), 1)
	_, err = f.be.Changes(context.Background(), "missing")
	testutil.Error(t, err)
}

func TestLumiPendingAndAnswer(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()

	// Not blocked: nothing pending, answering refuses.
	p, err := f.be.Pending(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.Nil(t, p)
	_, err = f.be.Answer(ctx, f.task.ID, "", lumi.Answer{Option: "1"})
	testutil.Error(t, err)

	// Question: transcript labels, screen digits.
	f.run.needs = []string{f.task.ID}
	writeTranscript(t, askLine)
	f.sess.tail = []byte("Which DB?\n❯ 1. Postgres\n  2. SQLite\n  3. Type something.\n")
	p, err = f.be.Pending(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, p.Kind, lumi.PromptQuestion)
	testutil.Equal(t, p.Options[1].Index, 2)

	_, err = f.be.Answer(ctx, f.task.ID, "stale", lumi.Answer{Option: "sqlite"})
	testutil.Contains(t, err.Error(), "changed")
	res, err := f.be.Answer(ctx, f.task.ID, p.ID, lumi.Answer{Option: "sqlite"})
	testutil.NoError(t, err)
	testutil.Equal(t, res.Chosen, "SQLite")
	testutil.True(t, res.StillWaiting)
	testutil.DeepEqual(t, f.sess.writes, []string{"2"})

	// Free text: digit, text, return.
	f.sess.writes = nil
	_, err = f.be.Answer(ctx, f.task.ID, p.ID, lumi.Answer{Text: "use duckdb"})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, f.sess.writes, []string{"3", "use duckdb", "\r"})

	// Permission on a destructive command needs confirmation; deny never does.
	writeTranscript(t, bashLine)
	f.sess.tail = []byte("Do you want to proceed?\n❯ 1. Yes\n  2. Yes, and don't ask again\n  3. No\n")
	p, err = f.be.Pending(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, p.Kind, lumi.PromptPermission)
	testutil.Equal(t, p.Risk, lumi.RiskDestructive)
	f.sess.writes = nil
	_, err = f.be.Answer(ctx, f.task.ID, p.ID, lumi.Answer{Option: "approve"})
	var nc *lumi.ErrNeedsConfirm
	testutil.True(t, errors.As(err, &nc))
	testutil.Equal(t, len(f.sess.writes), 0)
	_, err = f.be.Answer(ctx, f.task.ID, p.ID, lumi.Answer{Option: "deny"})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, f.sess.writes, []string{"\x1b"})
	f.sess.writes = nil
	_, err = f.be.Answer(ctx, f.task.ID, p.ID, lumi.Answer{Option: "approve", ConfirmedByUser: true})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, f.sess.writes, []string{"1"})

	// No transcript: an unknown prompt still reports the chooser's options.
	lumiTranscriptPath = func(*model.Task, config.Config) (string, error) { return "", nil }
	p, err = f.be.Pending(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, p.Kind, lumi.PromptUnknown)
	testutil.Equal(t, len(p.Options), 3)
	testutil.Equal(t, p.Risk, lumi.RiskDestructive)
	f.sess.writes = nil
	_, err = f.be.Answer(ctx, f.task.ID, p.ID, lumi.Answer{Option: "1"})
	testutil.True(t, errors.As(err, &nc))
	testutil.Equal(t, len(f.sess.writes), 0)

	f.run.sess = nil
	_, err = f.be.Answer(ctx, f.task.ID, "", lumi.Answer{Option: "1"})
	testutil.Error(t, err)
	p, _ = f.be.Pending(ctx, f.task.ID)
	testutil.Nil(t, p)
}

func TestLumiSend(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()
	f.sess.idle = true
	queued, err := f.be.Send(ctx, f.task.ID, "continue", false, "")
	testutil.NoError(t, err)
	testutil.False(t, queued)
	testutil.DeepEqual(t, f.sess.writes, []string{"continue\r"})
	f.sess.idle = false
	queued, err = f.be.Send(ctx, f.task.ID, "", true, "")
	testutil.NoError(t, err)
	testutil.True(t, queued)
	testutil.Equal(t, f.sess.writes[1], "\r")
	f.run.sess = nil
	_, err = f.be.Send(ctx, f.task.ID, "x", false, "")
	testutil.Error(t, err)
}

func ghStub(t *testing.T, responses map[string]struct {
	out string
	err error
}) *[][]string {
	t.Helper()
	var calls [][]string
	lumiGhRun = func(_ context.Context, _ string, args ...string) (string, error) {
		calls = append(calls, args)
		for prefix, r := range responses {
			if strings.HasPrefix(strings.Join(args, " "), prefix) {
				return r.out, r.err
			}
		}
		return "", errors.New("unexpected gh " + strings.Join(args, " "))
	}
	t.Cleanup(func() { lumiGhRun = execIn("gh", 30*time.Second) })
	return &calls
}

type ghResp = struct {
	out string
	err error
}

const prJSON = `{"number":7,"url":"https://github.com/o/r/pull/7","title":"T","state":"OPEN","isDraft":false,"reviewDecision":"APPROVED","mergeable":"MERGEABLE","headRefOid":"abc123def","statusCheckRollup":[{"name":"build","status":"COMPLETED","conclusion":"SUCCESS"},{"name":"lint","status":"COMPLETED","conclusion":"FAILURE"},{"context":"ci/x","state":"PENDING"}]}`

func TestLumiPRStatus(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()
	ghStub(t, map[string]ghResp{"pr view": {out: prJSON}})
	pr, err := f.be.PRStatus(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, pr.State, "open")
	testutil.Equal(t, pr.CI, "failing")
	testutil.Equal(t, pr.Review, "approved")
	testutil.DeepEqual(t, pr.Failing, []string{"lint"})

	pass := strings.Replace(strings.Replace(prJSON, `"conclusion":"FAILURE"`, `"conclusion":"SUCCESS"`, 1), `{"context":"ci/x","state":"PENDING"}`, `{"context":"ci/x","state":"SUCCESS"}`, 1)
	ghStub(t, map[string]ghResp{"pr view": {out: pass}})
	pr, _ = f.be.PRStatus(ctx, f.task.ID)
	testutil.Equal(t, pr.CI, "passing")
	pend := strings.Replace(pass, `"state":"SUCCESS"`, `"state":"PENDING"`, 1)
	ghStub(t, map[string]ghResp{"pr view": {out: pend}})
	pr, _ = f.be.PRStatus(ctx, f.task.ID)
	testutil.Equal(t, pr.CI, "pending")

	ghStub(t, map[string]ghResp{"pr view": {out: "no pull requests found for branch", err: errors.New("exit 1")}})
	pr, err = f.be.PRStatus(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.False(t, pr.Exists)

	// gh unavailable: fall back to the cached lifecycle.
	testutil.NoError(t, f.d.SetMeta(f.task.ID, "pr", "url", "https://github.com/o/r/pull/7"))
	testutil.NoError(t, f.d.SetMeta(f.task.ID, "pr", "state", "approved"))
	ghStub(t, map[string]ghResp{"pr view": {out: "", err: errors.New("gh: command not found")}})
	pr, err = f.be.PRStatus(ctx, f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, pr.Source, "cached")
	testutil.True(t, pr.Exists)

	_, err = f.be.PRStatus(ctx, "missing")
	testutil.Error(t, err)
	nb := &model.Task{Name: "nb", Status: model.StatusPending}
	testutil.NoError(t, f.d.Add(nb))
	_, err = f.be.PRStatus(ctx, nb.ID)
	testutil.Error(t, err)
}

func TestLumiPROpen(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()
	f.sess.idle = true

	// An open PR is returned, not recreated.
	calls := ghStub(t, map[string]ghResp{"pr view": {out: prJSON}})
	pr, err := f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{})
	testutil.NoError(t, err)
	testutil.Equal(t, pr.Number, 7)
	testutil.Equal(t, len(*calls), 1)

	// Skill method types /pr into the live session.
	noPR := ghResp{out: "no pull requests found", err: errors.New("exit 1")}
	ghStub(t, map[string]ghResp{"pr view": noPR})
	pr, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{Method: "skill"})
	testutil.NoError(t, err)
	testutil.Equal(t, pr.Source, "requested")
	testutil.DeepEqual(t, f.sess.writes, []string{"/pr\r"})
	f.run.needs = []string{f.task.ID}
	_, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{Method: "skill"})
	testutil.Error(t, err)
	f.run.needs = nil
	f.run.sess = nil
	_, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{Method: "skill"})
	testutil.Error(t, err)
	f.run.sess = f.sess

	// gh method refuses dirty trees and empty branches, then pushes and creates.
	git := func(status, count string) {
		lumiGit = func(_ context.Context, _ string, args ...string) (string, error) {
			switch strings.Join(args, " ") {
			case "status --porcelain":
				return status, nil
			case "rev-parse --verify --quiet main":
				return "", nil
			case "rev-list --count main..HEAD":
				return count, nil
			}
			return "", errors.New("n/a")
		}
	}
	t.Cleanup(func() { lumiGit = lumi.ExecGit })
	f.task.BaseBranch = "main"
	testutil.NoError(t, f.d.Update(f.task))
	git(" M a.go\n", "2")
	_, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{})
	testutil.Contains(t, err.Error(), "uncommitted")
	git("", "0")
	_, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{})
	testutil.Contains(t, err.Error(), "no commits")

	git("", "2")
	var pushed []string
	lumiGitRun = func(_ context.Context, _ string, args ...string) (string, error) {
		pushed = args
		return "", nil
	}
	t.Cleanup(func() { lumiGitRun = execIn("git", 90*time.Second) })
	var created []string
	lumiGhRun = func(_ context.Context, _ string, args ...string) (string, error) {
		switch args[1] {
		case "view":
			if created == nil {
				return "no pull requests found", errors.New("exit 1")
			}
			return prJSON, nil
		case "create":
			created = args
			return "https://github.com/o/r/pull/7", nil
		}
		return "", errors.New("unexpected")
	}
	t.Cleanup(func() { lumiGhRun = execIn("gh", 30*time.Second) })
	created = nil
	pr, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{Title: "My PR", Draft: true})
	testutil.NoError(t, err)
	testutil.Equal(t, pr.Number, 7)
	testutil.Equal(t, strings.Join(pushed, " "), "push -u origin argus/fix-login")
	line := strings.Join(created, " ")
	testutil.Contains(t, line, "--head argus/fix-login")
	testutil.Contains(t, line, "--base main")
	testutil.Contains(t, line, "--title My PR")
	testutil.Contains(t, line, "--draft")
	testutil.False(t, strings.Contains(line, "--fill"))

	created = nil
	_, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{})
	testutil.NoError(t, err)
	testutil.Contains(t, strings.Join(created, " "), "--fill")

	lumiGitRun = func(context.Context, string, ...string) (string, error) { return "denied", errors.New("x") }
	created = nil
	_, err = f.be.PROpen(ctx, f.task.ID, mcp.LumiPROpen{})
	testutil.Contains(t, err.Error(), "pushing")
}

func TestLumiPRMergeGuards(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()
	for want, mutate := range map[string]func(string) string{
		"failing":     func(s string) string { return s },
		"draft":       func(s string) string { return strings.Replace(s, `"isDraft":false`, `"isDraft":true`, 1) },
		"requested":   func(s string) string { return strings.Replace(s, `APPROVED`, `CHANGES_REQUESTED`, 1) },
		"conflicting": func(s string) string { return strings.Replace(s, `MERGEABLE`, `CONFLICTING`, 1) },
	} {
		body := mutate(prJSON)
		if want == "draft" || want == "requested" || want == "conflicting" {
			body = strings.Replace(body, `"conclusion":"FAILURE"`, `"conclusion":"SUCCESS"`, 1)
			body = strings.Replace(body, `{"context":"ci/x","state":"PENDING"}`, `{"context":"ci/x","state":"SUCCESS"}`, 1)
		}
		calls := ghStub(t, map[string]ghResp{"pr view": {out: body}})
		_, err := f.be.PRMerge(ctx, f.task.ID, "")
		testutil.Error(t, err)
		testutil.Contains(t, err.Error(), want)
		for _, c := range *calls {
			testutil.False(t, c[1] == "merge")
		}
	}

	ghStub(t, map[string]ghResp{"pr view": {out: "no pull requests found", err: errors.New("exit 1")}})
	_, err := f.be.PRMerge(ctx, f.task.ID, "")
	testutil.Contains(t, err.Error(), "no open pull request")
	ghStub(t, map[string]ghResp{"pr view": {out: "", err: errors.New("offline")}})
	_, err = f.be.PRMerge(ctx, f.task.ID, "")
	testutil.Error(t, err)

	green := strings.Replace(strings.Replace(prJSON, `"conclusion":"FAILURE"`, `"conclusion":"SUCCESS"`, 1), `{"context":"ci/x","state":"PENDING"}`, `{"context":"ci/x","state":"SUCCESS"}`, 1)
	for method, flag := range map[string]string{"": "--squash", "merge": "--merge", "rebase": "--rebase"} {
		var merge []string
		lumiGhRun = func(_ context.Context, _ string, args ...string) (string, error) {
			if args[1] == "merge" {
				merge = args
			}
			return green, nil
		}
		_, err = f.be.PRMerge(ctx, f.task.ID, method)
		testutil.NoError(t, err)
		testutil.Equal(t, strings.Join(merge, " "), "pr merge 7 "+flag+" --match-head-commit abc123def")
	}
	lumiGhRun = func(_ context.Context, _ string, args ...string) (string, error) {
		if args[1] == "merge" {
			return "boom", errors.New("x")
		}
		return green, nil
	}
	_, err = f.be.PRMerge(ctx, f.task.ID, "")
	testutil.Contains(t, err.Error(), "refused")
	t.Cleanup(func() { lumiGhRun = execIn("gh", 30*time.Second) })
}

func TestLumiBackendConstructorAndHelpers(t *testing.T) {
	f := newLumiFixture(t)
	testutil.True(t, f.srv.LumiBackend() != nil)
	testutil.Equal(t, firstNonEmptyStr("", "b"), "b")
	testutil.Equal(t, firstNonEmptyStr(), "")
	testutil.NoError(t, sleepCtx(context.Background(), time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	testutil.Error(t, sleepCtx(ctx, time.Hour))
	out, err := execIn("echo", time.Second)(context.Background(), "", "hi")
	testutil.NoError(t, err)
	testutil.Equal(t, out, "hi")
	p := &lumi.Prompt{Kind: lumi.PromptPlan}
	mergeScreen(p, nil)
	mergeScreen(p, []lumi.Option{{Index: 1, Label: "A"}})
	testutil.Equal(t, len(p.Options), 1)
}

func TestLumiPendingParallelCallsUseWorstRisk(t *testing.T) {
	f := newLumiFixture(t)
	f.run.needs = []string{f.task.ID}
	writeTranscript(t, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"/bin/rm -rf ~/x"}},{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/a"}}]}}`)
	f.sess.tail = []byte("Do you want to proceed?\n❯ 1. Yes\n  2. No\n")
	p, err := f.be.Pending(context.Background(), f.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, p.Risk, lumi.RiskDestructive)
	f.sess.writes = nil
	_, err = f.be.Answer(context.Background(), f.task.ID, p.ID, lumi.Answer{Option: "approve"})
	var nc *lumi.ErrNeedsConfirm
	testutil.True(t, errors.As(err, &nc))
	testutil.Equal(t, len(f.sess.writes), 0)
}

func TestLumiSendRefusedWhenPromptAppearsAfterSnapshot(t *testing.T) {
	f := newLumiFixture(t)
	f.run.needs = []string{f.task.ID}
	_, err := f.be.Send(context.Background(), f.task.ID, "1", false, "")
	testutil.Error(t, err)
	testutil.Equal(t, len(f.sess.writes), 0)
	f.run.needs = nil
	f.sess.tail = []byte("Do you want to proceed?\n❯ 1. Yes\n  2. No\n")
	_, err = f.be.Send(context.Background(), f.task.ID, "1", true, "")
	testutil.Error(t, err)
}

func TestLumiMergeRequiresPassingReviewedPinnedPR(t *testing.T) {
	f := newLumiFixture(t)
	green := strings.Replace(strings.Replace(prJSON, `"conclusion":"FAILURE"`, `"conclusion":"SUCCESS"`, 1), `{"context":"ci/x","state":"PENDING"}`, `{"context":"ci/x","state":"SUCCESS"}`, 1)
	for want, body := range map[string]string{
		"not passing":  strings.Replace(green, `,"statusCheckRollup":[`, `,"statusCheckRollup":[],"x":[`, 1),
		"review":       strings.Replace(green, "APPROVED", "REVIEW_REQUIRED", 1),
		"mergeability": strings.Replace(green, "MERGEABLE", "UNKNOWN", 1),
		"pin the head": strings.Replace(green, `"headRefOid":"abc123def",`, "", 1),
	} {
		ghStub(t, map[string]ghResp{"pr view": {out: body}})
		_, err := f.be.PRMerge(context.Background(), f.task.ID, "")
		testutil.Error(t, err)
		testutil.Contains(t, err.Error(), want)
	}
	expected := strings.Replace(green, `{"context":"ci/x","state":"SUCCESS"}`, `{"context":"ci/x","state":"EXPECTED"}`, 1)
	ghStub(t, map[string]ghResp{"pr view": {out: expected}})
	pr, _ := f.be.PRStatus(context.Background(), f.task.ID)
	testutil.Equal(t, pr.CI, "pending")
}

func TestLumiSendFromAgentIsMarked(t *testing.T) {
	f := newLumiFixture(t)
	ctx := context.Background()
	f.sess.idle = true
	coord := &model.Task{Name: "coord\nname", Project: "myapp"}
	testutil.NoError(t, f.d.Add(coord))

	_, err := f.be.Send(ctx, f.task.ID, "continue", false, coord.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, f.sess.writes[0], "[argus] from task coord name: continue\r")
	testutil.Equal(t, f.sess.origin, agentview.OriginSystem)

	_, err = f.be.Send(ctx, f.task.ID, "", true, "gone")
	testutil.NoError(t, err)
	testutil.Equal(t, f.sess.writes[1], "\r")
	testutil.Equal(t, f.sess.origin, agentview.OriginSystem)

	f.sess.idle = false
	_, err = f.be.Send(ctx, f.task.ID, "go", false, "gone")
	testutil.NoError(t, err)
	testutil.Equal(t, f.sess.writes[2], "[argus] from task gone: go\r")

	_, err = f.be.Send(ctx, f.task.ID, "my words", false, "")
	testutil.NoError(t, err)
	testutil.Equal(t, f.sess.writes[3], "my words\r")
	testutil.Equal(t, f.sess.origin, agentview.OriginUser)
}

// The daemon wires the notifier to the same decorator; with a Claude task or
// an unknown one it must leave text alone.
func TestBoardHintDecoratorLeavesOthersAlone(t *testing.T) {
	f := newLumiFixture(t)
	for _, id := range []string{f.task.ID, "missing"} {
		out, submitted := f.srv.boardHint(id, "[argus] x")
		testutil.Equal(t, out, "[argus] x")
		submitted()
	}
}
