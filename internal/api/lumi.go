package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/bridge"
	"github.com/argus-foundry/argus/internal/lastexchange"
	"github.com/argus-foundry/argus/internal/lumi"
	"github.com/argus-foundry/argus/internal/mcp"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// LumiBackend is the voice-control backend behind the MCP task_overview,
// task_activity, task_send_input, task_answer_prompt and task_pr_* tools. It
// reuses the runner, bridge verdicts, transcript locator and PR cache the REST
// handlers already use; it adds no new state.
func (s *Server) LumiBackend() mcp.LumiBackend { return apiLumi{s: s, voice: apiVoice{s: s}} }

type apiLumi struct {
	s     *Server
	voice apiVoice
}

// lumiGhRun and lumiGitRun are test seams for the PR tools.
var (
	lumiGhRun  = execIn("gh", 30*time.Second)
	lumiGitRun = execIn("git", 90*time.Second)

	// lumiAnswerSettle is how long an answered prompt gets before it is
	// re-checked, and lumiPause converts a keystroke pause into a wait.
	lumiAnswerSettle = 1500 * time.Millisecond
	lumiSleep        = sleepCtx

	// lumiTranscriptPath locates a task's structured transcript.
	lumiTranscriptPath = agent.ClaudeTranscriptPath
	lumiGit            = lumi.GitRunner(lumi.ExecGit)
)

func execIn(bin string, timeout time.Duration) func(ctx context.Context, dir string, args ...string) (string, error) {
	return func(ctx context.Context, dir string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// needsInputSet is the daemon-authoritative set of live sessions blocked on a
// human: the runner's scraper set, overridden by live bridge verdicts.
func (a apiLumi) needsInputSet() map[string]bool {
	set := idSet(a.s.runner.NeedsInputIDs())
	for id, st := range a.s.BridgeStates() {
		if st.NeedsInput {
			set[id] = true
		} else {
			delete(set, id)
		}
	}
	return set
}

func (a apiLumi) Sessions(ctx context.Context) ([]mcp.LumiSession, error) {
	tasks, err := a.s.db.Tasks()
	if err != nil {
		return nil, err
	}
	_, idleIDs := a.s.runner.RunningAndIdle()
	idleIDs = bridge.Override(idleIDs, a.s.BridgeStates(), bridge.Quiescent)
	idle := idSet(idleIDs)
	needs := a.needsInputSet()
	now := time.Now()
	out := make([]mcp.LumiSession, 0, len(tasks))
	for _, t := range tasks {
		if t == nil || t.Archived || t.IsResident() || t.Kind != "" {
			continue
		}
		live := a.s.runner.Get(t.ID) != nil || a.s.runner.HasPendingRestart(t.ID)
		start := t.StartedAt
		if start.IsZero() {
			start = t.CreatedAt
		}
		end := now
		if !t.EndedAt.IsZero() && !live {
			end = t.EndedAt
		}
		out = append(out, mcp.LumiSession{
			ID: t.ID, Name: t.Name, Project: t.Project, Status: t.Status.String(),
			Live: live, Idle: live && idle[t.ID], NeedsInput: live && needs[t.ID],
			ElapsedSeconds: max(int64(end.Sub(start).Seconds()), 0), Backend: t.Backend, Branch: t.Branch,
		})
	}
	return out, nil
}

func (a apiLumi) Projects(ctx context.Context) ([]string, error) {
	projects, err := a.s.db.Projects()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(projects))
	for n := range projects {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

func (a apiLumi) Activity(ctx context.Context, id string, limit int) (lumi.Feed, string, []string, error) {
	task, err := a.s.db.Get(id)
	if err != nil || task == nil {
		return lumi.Feed{}, "", nil, errors.New("task not found")
	}
	if path, perr := lumiTranscriptPath(task, a.s.db.Config()); perr == nil && path != "" {
		feed, ferr := lumi.FeedFromFile(path, limit)
		if ferr == nil {
			uxlog.Log("[lumi] activity task=%s events=%d", id, len(feed.Events))
			return feed, "transcript", nil, nil
		}
		uxlog.Log("[lumi] activity transcript read failed task=%s err=%v", id, ferr)
	}
	session, err := terminalSnapshotSession(a.s.runner, id)
	if err != nil {
		return lumi.Feed{}, "", nil, err
	}
	data, _, _, err := terminalOutputSnapshot(id, session, 64*1024)
	if err != nil {
		return lumi.Feed{}, "", nil, err
	}
	lines := lumi.CleanOutputLines(data, limit)
	uxlog.Log("[lumi] activity task=%s terminal lines=%d", id, len(lines))
	return lumi.Feed{}, "terminal", lines, nil
}

func (a apiLumi) Changes(ctx context.Context, id string) (lumi.Changes, error) {
	task, err := a.s.db.Get(id)
	if err != nil || task == nil || task.Worktree == "" {
		return lumi.Changes{}, errors.New("no worktree")
	}
	return lumi.WorktreeChanges(ctx, lumiGit, task.Worktree, task.Branch, task.BaseBranch)
}

// Pending reports the prompt a live session is blocked on. The transcript gives
// the question or the tool being asked about; the terminal gives the digits the
// chooser actually accepts.
func (a apiLumi) Pending(ctx context.Context, id string) (*lumi.Prompt, error) {
	sess := a.s.runner.Get(id)
	if sess == nil {
		return nil, nil
	}
	if !a.needsInputSet()[id] && !agent.BlockedOnPrompt(sess) {
		return nil, nil
	}
	return a.prompt(id, sess)
}

func (a apiLumi) prompt(id string, sess agent.SessionHandle) (*lumi.Prompt, error) {
	task, err := a.s.db.Get(id)
	if err != nil || task == nil {
		return nil, errors.New("task not found")
	}
	var p *lumi.Prompt
	if path, perr := lumiTranscriptPath(task, a.s.db.Config()); perr == nil && path != "" {
		if scan, serr := lumi.ScanFile(path); serr == nil {
			switch {
			case scan.Question != nil:
				p = scan.Question
			case len(scan.Subjects) > 0:
				p = lumi.PermissionPrompt(scan.Subjects)
			}
		}
	}
	screen := lumi.ParseScreenOptions(string(sess.RecentOutputTail(8 << 10)))
	if p == nil {
		p = lumi.UnknownPrompt(lumi.PromptID(id + fmt.Sprint(len(screen))))
	}
	mergeScreen(p, screen)
	return p, nil
}

// mergeScreen takes the chooser's own numbering. For a question the transcript
// labels are matched to screen rows so the digit is the one on screen.
func mergeScreen(p *lumi.Prompt, screen []lumi.Option) {
	if len(screen) == 0 {
		return
	}
	if p.Kind != lumi.PromptQuestion || len(p.Options) == 0 {
		p.Options = screen
		return
	}
	for i := range p.Options {
		matched := false
		for _, so := range screen {
			if strings.EqualFold(so.Label, p.Options[i].Label) {
				p.Options[i].Index, matched = so.Index, true
				break
			}
		}
		if matched {
			continue
		}
		for _, so := range screen {
			if strings.HasPrefix(strings.ToLower(so.Label), strings.ToLower(p.Options[i].Label)) {
				p.Options[i].Index = so.Index
				break
			}
		}
	}
	for _, so := range screen {
		found := false
		for _, o := range p.Options {
			if o.Index == so.Index {
				found = true
			}
		}
		if !found {
			p.Options = append(p.Options, so)
		}
	}
}

func (a apiLumi) Answer(ctx context.Context, id, promptID string, ans lumi.Answer) (mcp.LumiAnswerResult, error) {
	unlock, err := a.s.lockTaskMutation(ctx, id)
	if err != nil {
		return mcp.LumiAnswerResult{}, errors.New("canceled")
	}
	defer unlock()
	sess := a.s.runner.Get(id)
	if sess == nil {
		return mcp.LumiAnswerResult{}, errors.New("no live session")
	}
	p, err := a.Pending(ctx, id)
	if err != nil {
		return mcp.LumiAnswerResult{}, err
	}
	if p == nil {
		return mcp.LumiAnswerResult{}, errors.New("it isn't waiting on a prompt")
	}
	if promptID != "" && promptID != p.ID {
		return mcp.LumiAnswerResult{}, errors.New("that prompt has changed; read it again")
	}
	steps, chosen, err := lumi.PlanAnswer(p, ans)
	if err != nil {
		uxlog.Log("[lumi] answer refused task=%s kind=%s err=%v", id, p.Kind, err)
		return mcp.LumiAnswerResult{}, err
	}
	for _, st := range steps {
		if _, werr := a.write(ctx, sess, st.Data); werr != nil {
			uxlog.Log("[lumi] answer write failed task=%s err=%v", id, werr)
			return mcp.LumiAnswerResult{}, errors.New("could not confirm delivery")
		}
		if st.PauseMS > 0 {
			if serr := lumiSleep(ctx, time.Duration(st.PauseMS)*time.Millisecond); serr != nil {
				return mcp.LumiAnswerResult{}, serr
			}
		}
	}
	uxlog.Log("[lumi] answered task=%s kind=%s chosen=%q risk=%s confirmed=%v", id, p.Kind, chosen, p.Risk, ans.ConfirmedByUser)
	if serr := lumiSleep(ctx, lumiAnswerSettle); serr != nil {
		return mcp.LumiAnswerResult{Chosen: chosen}, nil
	}
	still := a.s.runner.Get(id) != nil && (a.needsInputSet()[id] || agent.BlockedOnPrompt(a.s.runner.Get(id)))
	return mcp.LumiAnswerResult{Chosen: chosen, StillWaiting: still}, nil
}

func (a apiLumi) write(ctx context.Context, sess agent.SessionHandle, data string) (int, error) {
	if acknowledged, ok := sess.(interface {
		WriteInputAcknowledged(context.Context, []byte, agentview.InputOrigin) (int, error)
	}); ok {
		return acknowledged.WriteInputAcknowledged(ctx, []byte(data), agentview.OriginUser)
	}
	return sess.WriteInput([]byte(data), agentview.OriginUser)
}

func (a apiLumi) Send(ctx context.Context, id, text string, enter bool, fromTask string) (bool, error) {
	sess := a.s.runner.Get(id)
	if sess == nil {
		return false, errors.New("no live session")
	}
	if a.needsInputSet()[id] || agent.BlockedOnPrompt(sess) {
		return false, errors.New("the session is waiting on a prompt")
	}
	queued := !sess.IsIdle()
	if enter && text == "" {
		text = "\r"
	}
	origin, onSent := agentview.OriginUser, func() {}
	if fromTask != "" {
		origin = agentview.OriginSystem
		if text != "\r" {
			text, onSent = a.agentInput(id, fromTask, text, queued)
		}
	}
	if err := a.voice.send(ctx, id, text, origin); err != nil {
		return false, err
	}
	onSent()
	return queued, nil
}

// agentInput marks text another agent typed, so the recipient does not take it
// for the person, and attaches the board hint when it starts a turn.
func (a apiLumi) agentInput(id, fromTask, text string, queued bool) (string, func()) {
	from := fromTask
	if t, err := a.s.db.Get(fromTask); err == nil && t != nil && t.Name != "" {
		from = t.Name
	}
	text = lastexchange.SystemTurnPrefix + "from task " + strings.Join(strings.Fields(from), " ") + ": " + text
	uxlog.Log("[lumi] input from agent task=%s from=%s", id, fromTask)
	if queued {
		return text, func() {}
	}
	return a.s.boardHint(id, text)
}

// ghPR is the slice of `gh pr view --json` the voice surface reads.
type ghPR struct {
	Number         int    `json:"number"`
	URL            string `json:"url"`
	Title          string `json:"title"`
	State          string `json:"state"`
	IsDraft        bool   `json:"isDraft"`
	ReviewDecision string `json:"reviewDecision"`
	Mergeable      string `json:"mergeable"`
	HeadRefOid     string `json:"headRefOid"`
	Checks         []struct {
		Name       string `json:"name"`
		Context    string `json:"context"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
	} `json:"statusCheckRollup"`
}

const ghPRFields = "number,url,title,state,isDraft,reviewDecision,mergeable,headRefOid,statusCheckRollup"

func summarizePR(g ghPR) mcp.LumiPR {
	pr := mcp.LumiPR{
		Exists: true, Number: g.Number, URL: g.URL, Title: g.Title, State: strings.ToLower(g.State), Draft: g.IsDraft,
		Mergeable: strings.ToLower(g.Mergeable), HeadSHA: g.HeadRefOid, Source: "live", Review: "none", CI: "none",
	}
	switch g.ReviewDecision {
	case "APPROVED":
		pr.Review = "approved"
	case "CHANGES_REQUESTED":
		pr.Review = "changes_requested"
	case "REVIEW_REQUIRED":
		pr.Review = "review_required"
	}
	failing, pending := false, false
	for _, c := range g.Checks {
		name := c.Name
		if name == "" {
			name = c.Context
		}
		switch strings.ToUpper(c.Conclusion + c.State) {
		case "FAILURE", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE", "ERROR":
			failing = true
			pr.Failing = append(pr.Failing, name)
			continue
		}
		if (c.Status != "" && !strings.EqualFold(c.Status, "COMPLETED")) || strings.EqualFold(c.State, "PENDING") || strings.EqualFold(c.State, "EXPECTED") {
			pending = true
		}
	}
	switch {
	case failing:
		pr.CI = "failing"
	case pending:
		pr.CI = "pending"
	case len(g.Checks) > 0:
		pr.CI = "passing"
	}
	sort.Strings(pr.Failing)
	return pr
}

func (a apiLumi) prTask(id string) (*model.Task, error) {
	task, err := a.s.db.Get(id)
	if err != nil || task == nil {
		return nil, errors.New("task not found")
	}
	if task.Branch == "" || task.Worktree == "" {
		return nil, errors.New("the task has no branch")
	}
	return task, nil
}

func (a apiLumi) PRStatus(ctx context.Context, id string) (mcp.LumiPR, error) {
	task, err := a.prTask(id)
	if err != nil {
		return mcp.LumiPR{}, err
	}
	out, gerr := lumiGhRun(ctx, task.Worktree, "pr", "view", task.Branch, "--json", ghPRFields)
	if gerr == nil {
		var g ghPR
		if json.Unmarshal([]byte(out), &g) == nil && g.Number > 0 {
			return summarizePR(g), nil
		}
	}
	if gerr != nil && strings.Contains(out, "no pull requests found") {
		return mcp.LumiPR{State: "none", Source: "live"}, nil
	}
	cached, perr := a.s.prLinkProjection(id)
	if perr != nil {
		return mcp.LumiPR{}, errors.New("GitHub isn't reachable")
	}
	uxlog.Log("[lumi] pr status falling back to cache task=%s", id)
	return mcp.LumiPR{
		Exists: cached.URL != "", URL: cached.URL, State: string(cached.Lifecycle), Source: "cached",
	}, nil
}

func (a apiLumi) PROpen(ctx context.Context, id string, o mcp.LumiPROpen) (mcp.LumiPR, error) {
	task, err := a.prTask(id)
	if err != nil {
		return mcp.LumiPR{}, err
	}
	if cur, serr := a.PRStatus(ctx, id); serr == nil && cur.Exists && cur.State == "open" {
		return cur, nil
	}
	if o.Method == "skill" {
		if a.s.runner.Get(id) == nil {
			return mcp.LumiPR{}, errors.New("the session isn't running, so it can't run /pr")
		}
		if a.needsInputSet()[id] {
			return mcp.LumiPR{}, errors.New("the session is waiting on a prompt")
		}
		if err := a.voice.Send(ctx, id, "/pr"); err != nil {
			return mcp.LumiPR{}, err
		}
		uxlog.Log("[lumi] pr requested via skill task=%s", id)
		return mcp.LumiPR{Source: "requested"}, nil
	}
	ch, cerr := lumi.WorktreeChanges(ctx, lumiGit, task.Worktree, task.Branch, task.BaseBranch)
	switch {
	case cerr != nil:
		return mcp.LumiPR{}, errors.New("could not read the worktree")
	case len(ch.Uncommitted) > 0:
		return mcp.LumiPR{}, errors.New("there are uncommitted changes; commit them or use method skill")
	case ch.Commits == 0:
		return mcp.LumiPR{}, errors.New("there are no commits to open a pull request for")
	}
	if out, perr := lumiGitRun(ctx, task.Worktree, "push", "-u", "origin", task.Branch); perr != nil {
		uxlog.Log("[lumi] push failed task=%s out=%q", id, out)
		return mcp.LumiPR{}, errors.New("pushing the branch failed")
	}
	args := []string{"pr", "create", "--head", task.Branch}
	if task.BaseBranch != "" {
		args = append(args, "--base", task.BaseBranch)
	}
	if o.Title != "" {
		args = append(args, "--title", o.Title, "--body", firstNonEmptyStr(o.Body, "Opened by Argus voice control for task "+task.Name+"."))
	} else {
		args = append(args, "--fill")
	}
	if o.Draft {
		args = append(args, "--draft")
	}
	if out, gerr := lumiGhRun(ctx, task.Worktree, args...); gerr != nil {
		uxlog.Log("[lumi] gh pr create failed task=%s out=%q", id, out)
		return mcp.LumiPR{}, errors.New("GitHub refused to create it")
	}
	uxlog.Log("[lumi] pr opened task=%s", id)
	return a.PRStatus(ctx, id)
}

func (a apiLumi) PRMerge(ctx context.Context, id, method string) (mcp.LumiPR, error) {
	task, err := a.prTask(id)
	if err != nil {
		return mcp.LumiPR{}, err
	}
	pr, err := a.PRStatus(ctx, id)
	if err != nil {
		return mcp.LumiPR{}, err
	}
	switch {
	case !pr.Exists || pr.State != "open":
		return mcp.LumiPR{}, errors.New("there is no open pull request")
	case pr.Source != "live":
		return mcp.LumiPR{}, errors.New("cannot verify CI right now")
	case pr.Draft:
		return mcp.LumiPR{}, errors.New("it is a draft")
	case pr.CI != "passing":
		return mcp.LumiPR{}, errors.New("CI is " + pr.CI + ", not passing")
	case pr.Review == "changes_requested" || pr.Review == "review_required":
		return mcp.LumiPR{}, errors.New("review is " + strings.ReplaceAll(pr.Review, "_", " "))
	case pr.Mergeable != "mergeable":
		return mcp.LumiPR{}, errors.New("mergeability is " + pr.Mergeable)
	case pr.HeadSHA == "":
		return mcp.LumiPR{}, errors.New("cannot pin the head commit")
	}
	flag := "--squash"
	switch method {
	case "merge":
		flag = "--merge"
	case "rebase":
		flag = "--rebase"
	}
	if out, gerr := lumiGhRun(ctx, task.Worktree, "pr", "merge", fmt.Sprint(pr.Number), flag, "--match-head-commit", pr.HeadSHA); gerr != nil {
		uxlog.Log("[lumi] merge failed task=%s out=%q", id, out)
		return mcp.LumiPR{}, errors.New("GitHub refused the merge")
	}
	uxlog.Log("[lumi] merged task=%s pr=%d method=%s", id, pr.Number, flag)
	return a.PRStatus(ctx, id)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
