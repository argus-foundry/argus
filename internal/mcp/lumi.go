package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/argus-foundry/argus/internal/lumi"
)

// LumiSession is one task as the voice surface sees it.
type LumiSession struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Project        string `json:"project"`
	Status         string `json:"status"`
	Live           bool   `json:"live"`
	Idle           bool   `json:"idle"`
	NeedsInput     bool   `json:"needs_input"`
	ElapsedSeconds int64  `json:"elapsed_seconds"`
	Backend        string `json:"backend,omitempty"`
	Branch         string `json:"branch,omitempty"`
}

// LumiPR is a pull request's spoken state.
type LumiPR struct {
	Exists    bool     `json:"exists"`
	Number    int      `json:"number,omitempty"`
	URL       string   `json:"url,omitempty"`
	Title     string   `json:"title,omitempty"`
	State     string   `json:"state,omitempty"` // open, merged, closed, none
	Draft     bool     `json:"draft,omitempty"`
	Review    string   `json:"review,omitempty"` // approved, changes_requested, review_required, none
	CI        string   `json:"ci,omitempty"`     // passing, failing, pending, none
	Failing   []string `json:"failing_checks,omitempty"`
	Mergeable string   `json:"mergeable,omitempty"`
	HeadSHA   string   `json:"head_sha,omitempty"`
	Source    string   `json:"source,omitempty"` // live or cached
}

// LumiPROpen are the options for opening a pull request.
type LumiPROpen struct {
	Title string
	Body  string
	Draft bool
	// Method is "gh" (push and create directly) or "skill" (type /pr into the
	// live session and let the agent run the full flow).
	Method string
}

// LumiAnswerResult is the outcome of answering a prompt.
type LumiAnswerResult struct {
	Chosen       string
	StillWaiting bool
}

// LumiBackend is the daemon side of the voice-control tools. internal/mcp
// cannot import internal/api (api imports mcp), so the daemon injects it.
type LumiBackend interface {
	Sessions(ctx context.Context) ([]LumiSession, error)
	Projects(ctx context.Context) ([]string, error)
	// Activity returns a structured feed; for backends with no transcript it
	// returns Source "terminal" and cleaned output lines instead.
	Activity(ctx context.Context, id string, limit int) (feed lumi.Feed, source string, lines []string, err error)
	Changes(ctx context.Context, id string) (lumi.Changes, error)
	// Pending returns the prompt a live session is blocked on, or nil.
	Pending(ctx context.Context, id string) (*lumi.Prompt, error)
	Answer(ctx context.Context, id, promptID string, a lumi.Answer) (LumiAnswerResult, error)
	// Send writes into a live session. enter with empty text presses Enter.
	// fromTask names the calling agent's task; empty means the caller relays
	// the person.
	Send(ctx context.Context, id, text string, enter bool, fromTask string) (queued bool, err error)
	PRStatus(ctx context.Context, id string) (LumiPR, error)
	PROpen(ctx context.Context, id string, o LumiPROpen) (LumiPR, error)
	PRMerge(ctx context.Context, id, method string) (LumiPR, error)
}

// LumiSkillDirs locates skills for the skill_* tools.
type LumiSkillDirs struct {
	// User is the user skills directory (<name>/SKILL.md), read-only here.
	User string
	// Drafts receives skill_save_from_task output. It is never the KB and never
	// a live skills directory, so saving cannot change any agent's behavior
	// until Darren promotes a draft.
	Drafts string
}

type lumiState struct {
	mu      sync.RWMutex
	backend LumiBackend
	skills  LumiSkillDirs
}

// SetLumi wires the voice-control tools. Safe to call after the listener is
// already serving. A nil backend removes them.
func (s *Server) SetLumi(b LumiBackend, skills LumiSkillDirs) {
	s.lumi.mu.Lock()
	s.lumi.backend, s.lumi.skills = b, skills
	s.lumi.mu.Unlock()
}

func (s *Server) lumiBackend() (LumiBackend, LumiSkillDirs) {
	s.lumi.mu.RLock()
	defer s.lumi.mu.RUnlock()
	return s.lumi.backend, s.lumi.skills
}

func (s *Server) lumiEnabled() bool {
	b, _ := s.lumiBackend()
	return b != nil
}

func lumiProps(extra map[string]interface{}) map[string]interface{} {
	p := map[string]interface{}{
		"id":      map[string]interface{}{"type": "string", "description": "Task id. Give id or name."},
		"name":    map[string]interface{}{"type": "string", "description": "Spoken task name, fuzzy matched (\"fix login\" finds fix-login-bug). Give id or name."},
		"project": map[string]interface{}{"type": "string", "description": "Optional project to disambiguate a name."},
	}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

func lumiObj(extra map[string]interface{}, required ...string) map[string]interface{} {
	o := map[string]interface{}{"type": "object", "properties": lumiProps(extra)}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

const lumiRead = " Returns JSON; read the speech field aloud."

// lumiToolDefs is the voice-control surface. Mutating tools need a loopback
// caller; none needs the Argus API token.
var lumiToolDefs = []Tool{
	{Name: "task_overview", Description: "Every live session with a one-line spoken status and a needs_input flag. Optional query fuzzy-filters by task name, project filters by project, include_finished adds sessions that are not running. needs_input sessions include prompt_kind." + lumiRead,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{
			"query":            map[string]interface{}{"type": "string", "description": "Spoken task name to filter by."},
			"project":          map[string]interface{}{"type": "string"},
			"include_finished": map[string]interface{}{"type": "boolean", "description": "Also list tasks with no live session."},
			"limit":            map[string]interface{}{"type": "integer", "description": "Max sessions, default 20."},
		}}},
	{Name: "task_activity", Description: "Clean recent activity of a task: assistant text, tool calls with names, files edited and test results, read from the agent's transcript (terminal output with control sequences stripped for other backends). limit is the number of events, default 12, max 50." + lumiRead,
		InputSchema: lumiObj(map[string]interface{}{"limit": map[string]interface{}{"type": "integer"}})},
	{Name: "task_changes", Description: "What a task changed in its worktree: files, lines added and removed, commits ahead of base, uncommitted files." + lumiRead,
		InputSchema: lumiObj(nil)},
	{Name: "task_send_input", Description: "Type a message into a LIVE session. Refused when the session is not running or is blocked on a prompt (use task_answer_prompt). If the agent is mid-turn the message queues for its next turn. Give text, or key \"enter\" to press Enter. Needs a loopback caller; no API token." + lumiRead,
		InputSchema: lumiObj(map[string]interface{}{
			"text": map[string]interface{}{"type": "string", "description": "Message to type, one plain line up to 8 KiB. A return is added."},
			"key":  map[string]interface{}{"type": "string", "enum": []string{"enter"}, "description": "Press a key instead of typing text."},
		})},
	{Name: "task_pending_prompts", Description: "Sessions blocked on a human, as structured data: a question with options, a plan awaiting approval, or a tool-permission request, each with a prompt_id, risk (none or destructive) and risk_reason. With no id or name it lists every blocked session." + lumiRead,
		InputSchema: lumiObj(nil)},
	{Name: "task_answer_prompt", Description: "Answer a pending prompt. option is a 1-based index, a label or fragment, or for permission and plan prompts approve or deny. text answers a question's free-text option. Pass prompt_id (required) from task_pending_prompts so a stale answer is refused. A destructive prompt (delete, force-push, merge, spend, send) is refused on approval unless confirmed_by_user is true, which the caller sets only after the human said yes. Needs a loopback caller; no API token." + lumiRead,
		InputSchema: lumiObj(map[string]interface{}{
			"option":            map[string]interface{}{"type": "string"},
			"text":              map[string]interface{}{"type": "string"},
			"prompt_id":         map[string]interface{}{"type": "string"},
			"confirmed_by_user": map[string]interface{}{"type": "boolean"},
		})},
	{Name: "task_pr_status", Description: "Pull request status for a task's branch: state, draft, CI result with failing check names, review decision and mergeability, with the cached lifecycle as a fallback." + lumiRead,
		InputSchema: lumiObj(nil)},
	{Name: "task_pr_open", Description: "Open a pull request for a task's branch. method gh (default) pushes the branch and creates the PR; method skill types /pr into the live session so the agent runs the full open-wait-fix flow. Returns the existing PR if one is open. Needs a loopback caller." + lumiRead,
		InputSchema: lumiObj(map[string]interface{}{
			"title":  map[string]interface{}{"type": "string"},
			"body":   map[string]interface{}{"type": "string"},
			"draft":  map[string]interface{}{"type": "boolean"},
			"method": map[string]interface{}{"type": "string", "enum": []string{"gh", "skill"}},
		})},
	{Name: "task_pr_merge", Description: "Merge a task's pull request. Refused unless confirm is true, and refused while CI is failing or pending, the PR is a draft, or changes are requested. method is squash (default), merge or rebase. Needs a loopback caller." + lumiRead,
		InputSchema: lumiObj(map[string]interface{}{
			"confirm": map[string]interface{}{"type": "boolean", "description": "Must be true."},
			"method":  map[string]interface{}{"type": "string", "enum": []string{"squash", "merge", "rebase"}},
		}, "confirm")},
	{Name: "argus_projects", Description: "Spoken-friendly list of projects and model aliases usable with task_start." + lumiRead,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}},
	{Name: "task_start", Description: "Create a task from spoken input. project is fuzzy matched, model accepts aliases (sonnet, opus, haiku, fable, \"opus 5.5\"). If a task with the same name already exists in the project it is returned with created false and nothing is started. Needs a loopback caller." + lumiRead,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{
			"project": map[string]interface{}{"type": "string"},
			"prompt":  map[string]interface{}{"type": "string"},
			"name":    map[string]interface{}{"type": "string"},
			"model":   map[string]interface{}{"type": "string"},
		}, "required": []string{"project", "prompt"}}},
	{Name: "skill_list", Description: "List Argus skills: builtin, user and saved drafts, with a one-line description. Optional query filters by name or description. Read-only." + lumiRead,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{"query": map[string]interface{}{"type": "string"}}}},
	{Name: "skill_read", Description: "Read one skill's SKILL.md by name. Read-only." + lumiRead,
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{"name": map[string]interface{}{"type": "string"}}, "required": []string{"name"}}},
	{Name: "skill_save_from_task", Description: "Save a skill draft from a task's result. The draft goes to the skill-drafts directory, never the knowledge base and never a live skills directory; an existing name is never overwritten. body defaults to the task's result. Needs a loopback caller." + lumiRead,
		InputSchema: lumiObj(map[string]interface{}{
			"skill_name":  map[string]interface{}{"type": "string", "description": "lowercase-kebab-case, at most 64 characters."},
			"description": map[string]interface{}{"type": "string", "description": "One sentence: what it does and when to use it."},
			"body":        map[string]interface{}{"type": "string", "description": "Markdown body. Defaults to the task's result."},
		}, "skill_name", "description")},
}

var lumiToolNames = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range lumiToolDefs {
		m[t.Name] = true
	}
	return m
}()

type lumiOut map[string]interface{}

func lumiOK(id interface{}, speech string, v lumiOut) *Response {
	if v == nil {
		v = lumiOut{}
	}
	v["ok"], v["speech"] = true, speech
	b, _ := json.Marshal(v)
	return toolResult(id, string(b))
}

func lumiFail(id interface{}, code, speech string, v lumiOut) *Response {
	if v == nil {
		v = lumiOut{}
	}
	v["ok"], v["speech"], v["error"] = false, speech, code
	b, _ := json.Marshal(v)
	return toolError(id, string(b))
}

func (s *Server) toolLumi(call *Request, name string, args json.RawMessage) *Response {
	b, skills := s.lumiBackend()
	id := call.ID
	if b == nil {
		return lumiFail(id, "unavailable", "Voice control is not available.", nil)
	}
	if len(args) == 0 {
		args = []byte(`{}`)
	}
	var p lumiArgs
	if err := json.Unmarshal(args, &p); err != nil {
		return lumiFail(id, "bad_arguments", "Those arguments are not valid.", nil)
	}
	if lumiMutations[name] && !call.voiceLocal {
		return lumiFail(id, "not_local", "That command only works from this computer.", nil)
	}
	ctx := s.shutdownCtx
	switch name {
	case "task_overview":
		return s.lumiOverview(ctx, id, b, p)
	case "argus_projects":
		return s.lumiProjects(ctx, id, b)
	case "task_start":
		return s.lumiStart(ctx, id, b, p, call.agentTask)
	case "skill_list":
		return lumiSkillList(id, skills, p.Query)
	case "skill_read":
		return lumiSkillRead(id, skills, p.Name)
	case "task_pending_prompts":
		if p.ID == "" && p.Name == "" {
			return s.lumiAllPrompts(ctx, id, b)
		}
	}
	sess, fail := s.lumiResolve(ctx, id, b, p, lumiMutations[name])
	if fail != nil {
		return fail
	}
	switch name {
	case "task_activity":
		return lumiActivity(ctx, id, b, sess, p.Limit)
	case "task_changes":
		return lumiChanges(ctx, id, b, sess)
	case "task_send_input":
		return lumiSend(ctx, id, b, sess, p, call.agentTask)
	case "task_pending_prompts":
		return lumiOnePrompt(ctx, id, b, sess)
	case "task_answer_prompt":
		return lumiAnswer(ctx, id, b, sess, p)
	case "task_pr_status":
		return lumiPR(id, sess, b.PRStatus)(ctx)
	case "task_pr_open":
		return lumiPROpenCall(ctx, id, b, sess, p)
	case "task_pr_merge":
		return lumiPRMergeCall(ctx, id, b, sess, p)
	case "skill_save_from_task":
		return s.lumiSkillSave(id, skills, sess, p)
	}
	return lumiFail(id, "unknown", "I don't know that command.", nil)
}

var lumiMutations = map[string]bool{
	"task_send_input": true, "task_answer_prompt": true, "task_pr_open": true,
	"task_pr_merge": true, "task_start": true, "skill_save_from_task": true,
}

type lumiArgs struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Project         string `json:"project"`
	Query           string `json:"query"`
	Limit           int    `json:"limit"`
	IncludeFinished bool   `json:"include_finished"`
	Text            string `json:"text"`
	Key             string `json:"key"`
	Option          string `json:"option"`
	PromptID        string `json:"prompt_id"`
	ConfirmedByUser bool   `json:"confirmed_by_user"`
	Title           string `json:"title"`
	Body            string `json:"body"`
	Draft           bool   `json:"draft"`
	Method          string `json:"method"`
	Confirm         bool   `json:"confirm"`
	Prompt          string `json:"prompt"`
	Model           string `json:"model"`
	SkillName       string `json:"skill_name"`
	Description     string `json:"description"`
}

func sessionState(s LumiSession) string {
	switch {
	case s.Live && s.NeedsInput:
		return "needs_input"
	case s.Live && s.Idle:
		return "idle"
	case s.Live:
		return "working"
	}
	return s.Status
}

func spokenDuration(sec int64) string {
	switch {
	case sec < 90:
		return "under a minute"
	case sec < 90*60:
		return fmt.Sprintf("%d minutes", (sec+30)/60)
	case sec < 48*3600:
		return fmt.Sprintf("%d hours", (sec+1800)/3600)
	}
	return fmt.Sprintf("%d days", sec/86400)
}

func say(s LumiSession) string {
	state := strings.ReplaceAll(sessionState(s), "_", " ")
	return fmt.Sprintf("%s: %s, %s.", s.Name, state, spokenDuration(s.ElapsedSeconds))
}

func (s *Server) lumiOverview(ctx context.Context, id interface{}, b LumiBackend, p lumiArgs) *Response {
	all, err := b.Sessions(ctx)
	if err != nil {
		return lumiFail(id, "failed", "I couldn't read the sessions.", nil)
	}
	if p.Query != "" {
		cands := make([]lumi.Candidate, len(all))
		for i, a := range all {
			cands[i] = lumi.Candidate{ID: a.ID, Name: a.Name, Project: a.Project}
		}
		keep := map[string]bool{}
		for _, m := range lumi.FindByName(p.Query, p.Project, cands) {
			keep[m.ID] = true
		}
		all = filterSessions(all, func(a LumiSession) bool { return keep[a.ID] })
	} else if p.Project != "" {
		all = filterSessions(all, func(a LumiSession) bool { return strings.EqualFold(a.Project, p.Project) })
	}
	if !p.IncludeFinished {
		all = filterSessions(all, func(a LumiSession) bool { return a.Live })
	}
	sort.SliceStable(all, func(i, j int) bool {
		ri, rj := stateRank(all[i]), stateRank(all[j])
		return ri < rj
	})
	counts := map[string]int{"live": 0, "working": 0, "idle": 0, "needs_input": 0}
	for _, a := range all {
		if !a.Live {
			continue
		}
		counts["live"]++
		counts[sessionState(a)]++
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	rows := make([]map[string]interface{}, 0, len(all))
	for i, a := range all {
		if i >= limit {
			break
		}
		row := map[string]interface{}{
			"id": a.ID, "name": a.Name, "project": a.Project, "status": a.Status,
			"state": sessionState(a), "live": a.Live, "needs_input": a.NeedsInput,
			"elapsed_seconds": a.ElapsedSeconds, "say": say(a),
		}
		if a.NeedsInput {
			if pr, perr := b.Pending(ctx, a.ID); perr == nil && pr != nil {
				row["prompt_kind"], row["prompt_id"] = pr.Kind, pr.ID
			}
		}
		rows = append(rows, row)
	}
	var speech string
	switch {
	case len(all) == 0 && p.Query != "":
		speech = "Nothing matches that name."
	case counts["live"] == 0:
		speech = "No sessions are running."
	default:
		speech = fmt.Sprintf("%d live: %d working, %d idle, %d need input.", counts["live"], counts["working"], counts["idle"], counts["needs_input"])
		if counts["needs_input"] > 0 {
			var names []string
			for _, a := range all {
				if a.Live && a.NeedsInput {
					names = append(names, a.Name)
				}
			}
			speech += " Waiting: " + strings.Join(names, ", ") + "."
		}
	}
	return lumiOK(id, speech, lumiOut{"counts": counts, "sessions": rows})
}

func filterSessions(in []LumiSession, keep func(LumiSession) bool) []LumiSession {
	out := in[:0:0]
	for _, a := range in {
		if keep(a) {
			out = append(out, a)
		}
	}
	return out
}

func stateRank(a LumiSession) int {
	switch sessionState(a) {
	case "needs_input":
		return 0
	case "working":
		return 1
	case "idle":
		return 2
	}
	return 3
}

// lumiResolve finds one task by id or fuzzy spoken name.
func (s *Server) lumiResolve(ctx context.Context, id interface{}, b LumiBackend, p lumiArgs, strict bool) (LumiSession, *Response) {
	if strings.TrimSpace(p.ID) == "" && strings.TrimSpace(p.Name) == "" {
		return LumiSession{}, lumiFail(id, "missing_target", "Tell me which task, by id or name.", nil)
	}
	all, err := b.Sessions(ctx)
	if err != nil {
		return LumiSession{}, lumiFail(id, "failed", "I couldn't read the sessions.", nil)
	}
	if want := strings.TrimSpace(p.ID); want != "" {
		for _, a := range all {
			if a.ID == want {
				return a, nil
			}
		}
		var hit *LumiSession
		for i := range all {
			if len(want) >= 3 && strings.HasPrefix(all[i].ID, want) {
				if hit != nil {
					return LumiSession{}, lumiFail(id, "ambiguous", "That id matches more than one task.", nil)
				}
				hit = &all[i]
			}
		}
		if hit != nil {
			return *hit, nil
		}
		return LumiSession{}, lumiFail(id, "not_found", "I can't find that task.", nil)
	}
	cands := make([]lumi.Candidate, len(all))
	byID := map[string]LumiSession{}
	for i, a := range all {
		cands[i] = lumi.Candidate{ID: a.ID, Name: a.Name, Project: a.Project}
		byID[a.ID] = a
	}
	ms := lumi.FindByName(p.Name, p.Project, cands)
	if m, ok := lumi.Best(ms); ok && (!strict || m.Score >= 80) {
		return byID[m.ID], nil
	} else if ok {
		return LumiSession{}, lumiFail(id, "name_too_loose", "I need the full task name or id before I change anything. Did you mean "+m.Name+"?", lumiOut{"matches": []map[string]string{{"id": m.ID, "name": m.Name, "project": m.Project}}})
	}
	if len(ms) == 0 {
		return LumiSession{}, lumiFail(id, "not_found", "I can't find a task called "+p.Name+".", nil)
	}
	var names []string
	var matches []map[string]string
	for i, m := range ms {
		if i >= 5 {
			break
		}
		names = append(names, m.Name)
		matches = append(matches, map[string]string{"id": m.ID, "name": m.Name, "project": m.Project})
	}
	return LumiSession{}, lumiFail(id, "ambiguous", fmt.Sprintf("%d tasks match: %s. Which one?", len(ms), strings.Join(names, ", ")), lumiOut{"matches": matches})
}

func lumiActivity(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession, limit int) *Response {
	feed, source, lines, err := b.Activity(ctx, sess.ID, limit)
	if err != nil {
		return lumiFail(id, "no_activity", "I couldn't read "+sess.Name+"'s activity.", nil)
	}
	if source == "terminal" {
		speech := "No clean activity feed for this backend."
		if n := len(lines); n > 0 {
			speech = "Latest output: " + lines[n-1]
		}
		return lumiOK(id, speech, lumiOut{"source": source, "lines": lines, "task_id": sess.ID})
	}
	return lumiOK(id, feed.Speak(), lumiOut{"source": source, "task_id": sess.ID, "events": feed.Events, "files_changed": feed.FilesChanged, "last_at": feed.LastAt})
}

func lumiChanges(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession) *Response {
	c, err := b.Changes(ctx, sess.ID)
	if err != nil {
		return lumiFail(id, "no_worktree", sess.Name+" has no readable worktree.", nil)
	}
	return lumiOK(id, c.Speak(), lumiOut{"task_id": sess.ID, "changes": c})
}

const maxLumiText = 8 * 1024

func lumiSend(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession, p lumiArgs, fromTask string) *Response {
	switch {
	case p.Text == "" && p.Key == "":
		return lumiFail(id, "missing_text", "What should I type?", nil)
	case p.Text != "" && p.Key != "":
		return lumiFail(id, "bad_arguments", "Give text or key, not both.", nil)
	case p.Key != "" && p.Key != "enter":
		return lumiFail(id, "bad_key", "Only the enter key can be pressed.", nil)
	case strings.HasPrefix(strings.TrimSpace(p.Text), "!") || strings.HasPrefix(strings.TrimSpace(p.Text), "/"):
		return lumiFail(id, "bad_text", "Messages can't start with ! or /, which run commands.", nil)
	case len(p.Text) > maxLumiText:
		return lumiFail(id, "too_long", "That message is too long.", nil)
	case strings.ContainsFunc(p.Text, func(r rune) bool { return (r < 0x20 && r != '\t') || r == 0x7f }):
		return lumiFail(id, "bad_text", "That message has control characters.", nil)
	}
	if !sess.Live {
		return lumiFail(id, "not_live", sess.Name+" isn't running.", lumiOut{"task_id": sess.ID})
	}
	if sess.NeedsInput {
		return lumiFail(id, "blocked_on_prompt", sess.Name+" is waiting on a prompt. Answer it instead.", lumiOut{"task_id": sess.ID})
	}
	queued, err := b.Send(ctx, sess.ID, p.Text, p.Key == "enter", fromTask)
	if err != nil {
		return lumiFail(id, "send_failed", "I couldn't confirm delivery to "+sess.Name+".", lumiOut{"task_id": sess.ID})
	}
	state, speech := "delivered", "Sent to "+sess.Name+"."
	if queued {
		state, speech = "queued", "Queued for "+sess.Name+"'s next turn."
	}
	return lumiOK(id, speech, lumiOut{"task_id": sess.ID, "state": state})
}

func (s *Server) lumiAllPrompts(ctx context.Context, id interface{}, b LumiBackend) *Response {
	all, err := b.Sessions(ctx)
	if err != nil {
		return lumiFail(id, "failed", "I couldn't read the sessions.", nil)
	}
	var rows []map[string]interface{}
	var names []string
	for _, a := range all {
		if !a.Live || !a.NeedsInput {
			continue
		}
		pr, perr := b.Pending(ctx, a.ID)
		if perr != nil || pr == nil {
			continue
		}
		rows = append(rows, map[string]interface{}{"task_id": a.ID, "name": a.Name, "project": a.Project, "prompt": pr})
		names = append(names, a.Name)
	}
	if len(rows) == 0 {
		return lumiOK(id, "Nothing is waiting on you.", lumiOut{"pending_prompts": []interface{}{}})
	}
	return lumiOK(id, fmt.Sprintf("%d waiting: %s.", len(rows), strings.Join(names, ", ")), lumiOut{"pending_prompts": rows})
}

func lumiOnePrompt(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession) *Response {
	if !sess.Live {
		return lumiOK(id, sess.Name+" isn't running.", lumiOut{"task_id": sess.ID, "pending_prompts": []interface{}{}})
	}
	pr, err := b.Pending(ctx, sess.ID)
	if err != nil {
		return lumiFail(id, "failed", "I couldn't read "+sess.Name+"'s prompt.", nil)
	}
	if pr == nil {
		return lumiOK(id, sess.Name+" isn't waiting on anything.", lumiOut{"task_id": sess.ID, "pending_prompts": []interface{}{}})
	}
	speech := pr.Question
	if pr.Risk == lumi.RiskDestructive {
		speech += " This looks destructive: " + pr.RiskReason + "."
	}
	return lumiOK(id, sess.Name+" asks: "+speech, lumiOut{"task_id": sess.ID, "pending_prompts": []interface{}{pr}})
}

func lumiAnswer(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession, p lumiArgs) *Response {
	if !sess.Live {
		return lumiFail(id, "not_live", sess.Name+" isn't running.", lumiOut{"task_id": sess.ID})
	}
	if strings.TrimSpace(p.PromptID) == "" {
		return lumiFail(id, "missing_prompt_id", "Read the prompt first and pass its prompt_id.", lumiOut{"task_id": sess.ID})
	}
	res, err := b.Answer(ctx, sess.ID, p.PromptID, lumi.Answer{Option: p.Option, Text: p.Text, ConfirmedByUser: p.ConfirmedByUser})
	if err != nil {
		var nc *lumi.ErrNeedsConfirm
		if errors.As(err, &nc) {
			return lumiFail(id, "needs_confirm", "That looks destructive: "+nc.Reason+". Ask the user, then retry with confirmed_by_user true.",
				lumiOut{"task_id": sess.ID, "risk_reason": nc.Reason})
		}
		return lumiFail(id, "answer_failed", err.Error(), lumiOut{"task_id": sess.ID})
	}
	speech := "Answered " + res.Chosen + " for " + sess.Name + "."
	if res.StillWaiting {
		speech += " It still looks blocked; check again."
	}
	return lumiOK(id, speech, lumiOut{"task_id": sess.ID, "chosen": res.Chosen, "still_waiting": res.StillWaiting})
}

func speakPR(name string, pr LumiPR) string {
	if !pr.Exists {
		return name + " has no pull request."
	}
	s := fmt.Sprintf("%s: pull request %d is %s", name, pr.Number, pr.State)
	if pr.Draft {
		s += " draft"
	}
	if pr.State == "open" {
		s += fmt.Sprintf(", CI %s, review %s", strings.ReplaceAll(pr.CI, "_", " "), strings.ReplaceAll(pr.Review, "_", " "))
		if len(pr.Failing) > 0 {
			s += ". Failing: " + strings.Join(pr.Failing, ", ")
		}
	}
	return s + "."
}

func lumiPR(id interface{}, sess LumiSession, f func(context.Context, string) (LumiPR, error)) func(context.Context) *Response {
	return func(ctx context.Context) *Response {
		pr, err := f(ctx, sess.ID)
		if err != nil {
			return lumiFail(id, "pr_failed", "I couldn't read the pull request for "+sess.Name+": "+err.Error(), nil)
		}
		return lumiOK(id, speakPR(sess.Name, pr), lumiOut{"task_id": sess.ID, "pr": pr})
	}
}

func lumiPROpenCall(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession, p lumiArgs) *Response {
	if p.Method != "" && p.Method != "gh" && p.Method != "skill" {
		return lumiFail(id, "bad_method", "Method must be gh or skill.", nil)
	}
	pr, err := b.PROpen(ctx, sess.ID, LumiPROpen{Title: p.Title, Body: p.Body, Draft: p.Draft, Method: p.Method})
	if err != nil {
		return lumiFail(id, "pr_failed", "I couldn't open a pull request for "+sess.Name+": "+err.Error(), nil)
	}
	speech := speakPR(sess.Name, pr)
	if pr.Source == "requested" {
		speech = "Asked " + sess.Name + " to open the pull request."
	}
	return lumiOK(id, speech, lumiOut{"task_id": sess.ID, "pr": pr})
}

func lumiPRMergeCall(ctx context.Context, id interface{}, b LumiBackend, sess LumiSession, p lumiArgs) *Response {
	if !p.Confirm {
		return lumiFail(id, "needs_confirm", "Merging needs explicit confirmation. Ask the user, then pass confirm true.", lumiOut{"task_id": sess.ID})
	}
	switch p.Method {
	case "", "squash", "merge", "rebase":
	default:
		return lumiFail(id, "bad_method", "Method must be squash, merge or rebase.", nil)
	}
	pr, err := b.PRMerge(ctx, sess.ID, p.Method)
	if err != nil {
		return lumiFail(id, "merge_refused", "I didn't merge "+sess.Name+": "+err.Error(), lumiOut{"task_id": sess.ID})
	}
	return lumiOK(id, "Merged "+sess.Name+".", lumiOut{"task_id": sess.ID, "pr": pr})
}
