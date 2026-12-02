package lumi

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Prompt kinds.
const (
	PromptQuestion   = "question"
	PromptPlan       = "plan"
	PromptPermission = "permission"
	PromptUnknown    = "unknown"
)

// Risk values on a prompt.
const (
	RiskNone        = "none"
	RiskDestructive = "destructive"
)

// Option is one selectable answer. Index is the number shown next to it in the
// terminal chooser.
type Option struct {
	Index       int    `json:"index"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Risky       bool   `json:"risky,omitempty"`
}

// Prompt is a session blocked on a human: a question, a plan awaiting approval
// or a tool-permission request. Argus only exposes it and accepts an answer;
// the standing rules for answering live with the caller.
type Prompt struct {
	ID          string   `json:"prompt_id"`
	Kind        string   `json:"kind"`
	Question    string   `json:"question,omitempty"`
	Header      string   `json:"header,omitempty"`
	Options     []Option `json:"options,omitempty"`
	MultiSelect bool     `json:"multi_select,omitempty"`
	// Questions is the number of questions in one AskUserQuestion call.
	Questions  int    `json:"questions,omitempty"`
	Tool       string `json:"tool,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Risk       string `json:"risk"`
	RiskReason string `json:"risk_reason,omitempty"`
}

// ToolRef is an unanswered tool call found at the end of a transcript.
type ToolRef struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// Scan is what the transcript tail says is pending.
type Scan struct {
	// Question is the newest unanswered AskUserQuestion or ExitPlanMode call.
	Question *Prompt
	// Subjects are every unanswered other tool call, oldest first. A
	// permission dialog may be about any of them, so risk is the worst.
	Subjects []ToolRef
}

// ScanFile reads the tail of the transcript at path.
func ScanFile(path string) (Scan, error) {
	f, err := os.Open(path) //nolint:gosec // path is built from daemon-known task state
	if err != nil {
		return Scan{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Scan{}, err
	}
	var r io.Reader = f
	if info.Size() > tailBytes {
		if _, err := f.Seek(info.Size()-tailBytes, io.SeekStart); err != nil {
			return Scan{}, err
		}
		br := bufio.NewReader(f)
		if _, err := br.ReadBytes('\n'); err != nil {
			return Scan{}, nil
		}
		r = br
	}
	return ScanPending(r)
}

// ScanPending scans JSONL from r and reports unanswered tool calls.
func ScanPending(r io.Reader) (Scan, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	pending := map[string]ToolRef{}
	var order []string
	for {
		raw, err := readLine(br)
		if len(raw) > 0 {
			isUser := bytes.Contains(raw, []byte(`"type":"user"`))
			isAsst := bytes.Contains(raw, []byte(`"type":"assistant"`))
			if isUser || isAsst {
				var e tEntry
				if json.Unmarshal(raw, &e) == nil && !e.IsSidechain {
					var blocks []tBlock
					_ = json.Unmarshal(e.Message.Content, &blocks)
					for _, b := range blocks {
						switch {
						case e.Type == "assistant" && b.Type == "tool_use":
							pending[b.ID] = ToolRef{ID: b.ID, Name: b.Name, Input: b.Input}
							order = append(order, b.ID)
						case e.Type == "user" && b.Type == "tool_result":
							delete(pending, b.ToolUseID)
						case e.Type == "user" && b.Type == "text" && strings.HasPrefix(strings.TrimSpace(b.Text), "[Request interrupted by user"):
							clear(pending)
						}
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Scan{}, err
		}
	}
	var s Scan
	var subjects []ToolRef
	for i := len(order) - 1; i >= 0; i-- {
		ref, ok := pending[order[i]]
		if !ok {
			continue
		}
		switch ref.Name {
		case "AskUserQuestion":
			if s.Question == nil {
				s.Question = questionPrompt(ref)
			}
		case "ExitPlanMode":
			if s.Question == nil {
				s.Question = planPrompt(ref)
			}
		default:
			subjects = append(subjects, ref)
		}
	}
	for i := len(subjects) - 1; i >= 0; i-- {
		s.Subjects = append(s.Subjects, subjects[i])
	}
	return s, nil
}

func questionPrompt(ref ToolRef) *Prompt {
	var in struct {
		Questions []struct {
			Question    string `json:"question"`
			Header      string `json:"header"`
			MultiSelect bool   `json:"multiSelect"`
			Options     []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	p := &Prompt{ID: PromptID(ref.ID), Kind: PromptQuestion, Risk: RiskNone}
	if json.Unmarshal(ref.Input, &in) != nil || len(in.Questions) == 0 {
		return p
	}
	q := in.Questions[0]
	p.Questions = len(in.Questions)
	p.Question = clip(oneLine(q.Question), 400)
	p.Header = clip(oneLine(q.Header), 60)
	p.MultiSelect = q.MultiSelect
	for i, o := range q.Options {
		opt := Option{Index: i + 1, Label: clip(oneLine(o.Label), 120), Description: clip(oneLine(o.Description), 200)}
		if reason := DestructiveText(opt.Label); reason != "" {
			opt.Risky = true
			p.Risk, p.RiskReason = RiskDestructive, "option \""+opt.Label+"\": "+reason
		}
		p.Options = append(p.Options, opt)
	}
	return p
}

func planPrompt(ref ToolRef) *Prompt {
	var in struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(ref.Input, &in)
	return &Prompt{
		ID: PromptID(ref.ID), Kind: PromptPlan, Risk: RiskNone,
		Question: "Plan awaiting approval.", Detail: clip(oneLine(in.Plan), 600),
	}
}

// PermissionPrompt describes a tool-permission dialog about the unanswered
// calls. The dialog may be about any of them, so the prompt names the oldest
// and its risk is the worst of all.
func PermissionPrompt(subjects []ToolRef) *Prompt {
	first := subjects[0]
	text, _ := ToolSummary(first.Name, first.Input)
	p := &Prompt{
		ID: PromptID(first.ID), Kind: PromptPermission, Tool: first.Name, Detail: text,
		Question: "Allow " + text + "?", Risk: RiskNone,
	}
	if len(subjects) > 1 {
		p.Detail += " (and " + itoa(len(subjects)-1) + " more pending)"
	}
	for _, sub := range subjects {
		t, _ := ToolSummary(sub.Name, sub.Input)
		if reason := DestructiveTool(sub.Name, bashCommand(sub.Input), t); reason != "" {
			p.Risk, p.RiskReason = RiskDestructive, reason
			break
		}
	}
	return p
}

// UnknownPrompt is a blocked session whose prompt could not be identified from
// the transcript. It fails closed: any answer other than deny needs confirmation.
func UnknownPrompt(id string) *Prompt {
	return &Prompt{
		ID: id, Kind: PromptUnknown, Question: "The session is waiting for input.",
		Risk: RiskDestructive, RiskReason: "I could not identify what is being approved",
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// PromptID is a short stable id for a tool call, used to refuse an answer that
// was meant for an earlier prompt.
func PromptID(toolUseID string) string {
	sum := sha256.Sum256([]byte(toolUseID))
	return hex.EncodeToString(sum[:])[:8]
}

var screenOptionRe = regexp.MustCompile(`(?m)^[\s│|]*(?:[❯>›]\s*)?(\d{1,2})\.\s+(\S.*?)\s*[│|]?\s*$`)

// ParseScreenOptions reads the newest numbered chooser from stripped terminal
// text. The numbers are the digits the chooser accepts, so they are the ground
// truth for which key picks which option.
func ParseScreenOptions(text string) []Option {
	matches := screenOptionRe.FindAllStringSubmatch(oneLinePreserve(text), -1)
	var rev []Option
	next := 0
	for i := len(matches) - 1; i >= 0; i-- {
		n, _ := strconv.Atoi(matches[i][1])
		if len(rev) == 0 {
			rev = append(rev, Option{Index: n, Label: clip(oneLine(matches[i][2]), 120)})
			next = n - 1
			if n == 1 {
				break
			}
			continue
		}
		if n != next {
			break
		}
		rev = append(rev, Option{Index: n, Label: clip(oneLine(matches[i][2]), 120)})
		next--
		if n == 1 {
			break
		}
	}
	if len(rev) == 0 || rev[len(rev)-1].Index != 1 {
		return nil
	}
	out := make([]Option, 0, len(rev))
	for i := len(rev) - 1; i >= 0; i-- {
		out = append(out, rev[i])
	}
	return out
}

// oneLinePreserve strips control sequences but keeps line structure.
func oneLinePreserve(s string) string {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(controlChar.ReplaceAllString(stripANSI(l), ""), " \t")
	}
	return strings.Join(lines, "\n")
}

// Answer is a caller's reply to a pending prompt.
type Answer struct {
	// Option is a 1-based index, a label (or fragment of one), or for
	// permission and plan prompts approve / deny.
	Option string
	// Text is free text, used with a question's "other" option.
	Text string
	// ConfirmedByUser must be true to approve a destructive prompt.
	ConfirmedByUser bool
}

// Step is one write into the session.
type Step struct {
	Data    string
	PauseMS int
}

// ErrNeedsConfirm is returned when an answer would approve a destructive
// action without ConfirmedByUser.
type ErrNeedsConfirm struct{ Reason string }

func (e *ErrNeedsConfirm) Error() string {
	return "needs explicit user confirmation: " + e.Reason
}

var (
	approveWords = map[string]bool{"approve": true, "yes": true, "allow": true, "accept": true, "ok": true, "go": true}
	denyWords    = map[string]bool{"deny": true, "no": true, "reject": true, "cancel": true, "decline": true}
	broadGrantRe = regexp.MustCompile(`(?i)don'?t ask again|do not ask again|always|all edits|this session|auto-?accept|clear context|bypass`)
	otherRe      = regexp.MustCompile(`(?i)^(type something|other|chat about this|something else|tell claude)`)
)

// PlanAnswer turns an answer into the keystrokes that deliver it and the label
// of what was chosen. It never picks a broad "don't ask again" grant for an
// approve, and refuses to approve a destructive prompt without confirmation.
func PlanAnswer(p *Prompt, a Answer) ([]Step, string, error) {
	if p == nil {
		return nil, "", errors.New("no pending prompt")
	}
	if p.Questions > 1 || p.MultiSelect {
		return nil, "", errors.New("this prompt has several steps; answer it in the terminal or with task_send_input")
	}
	opt := strings.ToLower(strings.TrimSpace(a.Option))
	text := strings.TrimSpace(a.Text)
	if opt == "" && text == "" {
		return nil, "", errors.New("give option or text")
	}
	if opt != "" && text != "" {
		return nil, "", errors.New("give option or text, not both")
	}
	if text != "" {
		return planText(p, text, a.ConfirmedByUser)
	}
	if denyWords[opt] {
		return []Step{{Data: "\x1b"}}, "deny", nil
	}
	var chosen *Option
	switch {
	case approveWords[opt]:
		chosen = approveOption(p)
		if chosen == nil {
			return nil, "", errors.New("cannot tell which option approves; pick one by index from options")
		}
	default:
		chosen = matchOption(p.Options, opt)
		if chosen == nil {
			return nil, "", fmt.Errorf("no option matches %q", a.Option)
		}
	}
	if chosen.Index < 1 || chosen.Index > 9 {
		return nil, "", errors.New("option number out of range")
	}
	if risky := p.Risk == RiskDestructive && (p.Kind != PromptQuestion || chosen.Risky); risky && !a.ConfirmedByUser {
		return nil, "", &ErrNeedsConfirm{Reason: p.RiskReason}
	}
	return []Step{{Data: strconv.Itoa(chosen.Index)}}, chosen.Label, nil
}

func planText(p *Prompt, text string, confirmed bool) ([]Step, string, error) {
	if p.Kind != PromptQuestion {
		return nil, "", errors.New("free text answers are only supported for questions")
	}
	if len([]rune(text)) > 500 || controlChar.MatchString(text) || strings.ContainsAny(text, "\n\x1b") {
		return nil, "", errors.New("text must be one plain line under 500 characters")
	}
	var other *Option
	for i := range p.Options {
		if otherRe.MatchString(p.Options[i].Label) {
			other = &p.Options[i]
		}
	}
	if other == nil || other.Index > 9 {
		return nil, "", errors.New("this question has no free-text option")
	}
	if p.Risk == RiskDestructive && !confirmed {
		return nil, "", &ErrNeedsConfirm{Reason: p.RiskReason}
	}
	return []Step{{Data: strconv.Itoa(other.Index), PauseMS: 400}, {Data: text, PauseMS: 200}, {Data: "\r"}}, other.Label, nil
}

func approveOption(p *Prompt) *Option {
	switch p.Kind {
	case PromptPermission:
		if len(p.Options) == 0 {
			return &Option{Index: 1, Label: "Yes"}
		}
		for i := range p.Options {
			l := p.Options[i].Label
			if strings.HasPrefix(strings.ToLower(l), "yes") && !broadGrantRe.MatchString(l) {
				return &p.Options[i]
			}
		}
	case PromptPlan:
		for i := range p.Options {
			if strings.Contains(strings.ToLower(p.Options[i].Label), "manually approve") {
				return &p.Options[i]
			}
		}
	}
	return nil
}

func matchOption(opts []Option, opt string) *Option {
	if n, err := strconv.Atoi(opt); err == nil {
		for i := range opts {
			if opts[i].Index == n {
				return &opts[i]
			}
		}
		return nil
	}
	var hit *Option
	for i := range opts {
		if strings.Contains(strings.ToLower(opts[i].Label), opt) {
			if hit != nil {
				return nil
			}
			hit = &opts[i]
		}
	}
	return hit
}
