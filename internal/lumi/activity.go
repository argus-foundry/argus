// Package lumi holds the pure logic behind the voice-control MCP tools:
// a clean activity feed read from a Claude JSONL transcript, structured
// pending-prompt extraction, destructive-action classification, spoken-name
// matching and model aliases. It imports no agent, db or api package so the
// MCP layer and the daemon backend share one tested implementation.
package lumi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/sanitize"
)

const (
	// DefaultEvents / MaxEvents bound the activity window a caller can ask for.
	DefaultEvents = 12
	MaxEvents     = 50

	tailBytes    = 2 << 20
	maxLineBytes = 4 << 20
	maxTextRunes = 400
	maxLineRunes = 160
)

// Event kinds in the activity feed.
const (
	KindAssistantText = "assistant_text"
	KindToolCall      = "tool_call"
	KindToolResult    = "tool_result"
	KindUserMessage   = "user_message"
)

// Event is one entry of the activity feed. Text is always plain, single-purpose
// and bounded; no terminal control sequences survive.
type Event struct {
	Kind    string   `json:"kind"`
	Text    string   `json:"text,omitempty"`
	Tool    string   `json:"tool,omitempty"`
	Files   []string `json:"files,omitempty"`
	IsError bool     `json:"is_error,omitempty"`
	// Outcome is set on tool results that look like a test run: tests_passed
	// or tests_failed. Other results leave it empty.
	Outcome string `json:"outcome,omitempty"`
	At      string `json:"at,omitempty"`
}

// Feed is the activity window plus rolled-up facts.
type Feed struct {
	Events       []Event  `json:"events"`
	FilesChanged []string `json:"files_changed,omitempty"`
	LastAt       string   `json:"last_at,omitempty"`
}

type tUse struct {
	name  string
	input json.RawMessage
}

type tBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

type tEntry struct {
	Type        string `json:"type"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Timestamp   string `json:"timestamp"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

var (
	reminderRe  = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	testCmdRe   = regexp.MustCompile(`(?i)\b(go test|pytest|jest|vitest|rspec|npm (run )?test|yarn test|pnpm test|cargo test|make (test|pre-pr)|mix test|swift test)\b`)
	testFailRe  = regexp.MustCompile(`(?i)(--- FAIL|\bFAIL\b|\b[1-9]\d* (failed|failing)\b|\bfailures?:\s*[1-9]|\berrors?:\s*[1-9]|Tests?:.*\b[1-9]\d* failed)`)
	testPassRe  = regexp.MustCompile(`(?i)(^ok\s|\bPASS\b|\b\d+ (passed|passing)\b|0 failures|all tests passed|Tests?:.*\bpassed)`)
	whitespace  = regexp.MustCompile(`\s+`)
	controlChar = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f]`)
)

// FeedFromFile reads the tail of the transcript at path and returns the last
// limit events. A missing file returns the error; a parse problem in one line
// only drops that line.
func FeedFromFile(path string, limit int) (Feed, error) {
	f, err := os.Open(path) //nolint:gosec // path is built from daemon-known task state
	if err != nil {
		return Feed{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Feed{}, err
	}
	var r io.Reader = f
	if info.Size() > tailBytes {
		if _, err := f.Seek(info.Size()-tailBytes, io.SeekStart); err != nil {
			return Feed{}, err
		}
		br := bufio.NewReader(f)
		if _, err := br.ReadBytes('\n'); err != nil {
			return Feed{}, nil
		}
		r = br
	}
	return BuildFeed(r, limit)
}

// BuildFeed scans JSONL from r and returns the last limit events.
func BuildFeed(r io.Reader, limit int) (Feed, error) {
	if limit <= 0 {
		limit = DefaultEvents
	}
	limit = min(limit, MaxEvents)
	br := bufio.NewReaderSize(r, 64<<10)
	var (
		all   []Event
		uses  = map[string]tUse{}
		files []string
		seen  = map[string]bool{}
	)
	for {
		raw, err := readLine(br)
		if len(raw) > 0 {
			isUser := bytes.Contains(raw, []byte(`"type":"user"`))
			isAsst := bytes.Contains(raw, []byte(`"type":"assistant"`))
			if isUser || isAsst {
				var e tEntry
				if json.Unmarshal(raw, &e) == nil && !e.IsSidechain && !e.IsMeta {
					evs := entryEvents(e, uses)
					for _, ev := range evs {
						for _, p := range ev.Files {
							if ev.Kind == KindToolCall && !seen[p] {
								seen[p] = true
								files = append(files, p)
							}
						}
					}
					all = append(all, evs...)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Feed{}, err
		}
	}
	feed := Feed{FilesChanged: files}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	feed.Events = all
	if n := len(all); n > 0 {
		feed.LastAt = all[n-1].At
	}
	return feed, nil
}

func entryEvents(e tEntry, uses map[string]tUse) []Event {
	var blocks []tBlock
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		var s string
		if json.Unmarshal(e.Message.Content, &s) == nil && e.Type == "user" {
			if t := humanText(s); t != "" {
				return []Event{{Kind: KindUserMessage, Text: clip(t, maxTextRunes), At: e.Timestamp}}
			}
		}
		if e.Type == "assistant" {
			if t := oneLine(s); t != "" {
				return []Event{{Kind: KindAssistantText, Text: clip(t, maxTextRunes), At: e.Timestamp}}
			}
		}
		return nil
	}
	var out []Event
	for _, b := range blocks {
		switch {
		case e.Type == "assistant" && b.Type == "text":
			if t := oneLine(b.Text); t != "" {
				out = append(out, Event{Kind: KindAssistantText, Text: clip(t, maxTextRunes), At: e.Timestamp})
			}
		case e.Type == "assistant" && b.Type == "tool_use":
			uses[b.ID] = tUse{name: b.Name, input: b.Input}
			text, files := ToolSummary(b.Name, b.Input)
			out = append(out, Event{Kind: KindToolCall, Tool: b.Name, Text: text, Files: files, At: e.Timestamp})
		case e.Type == "user" && b.Type == "tool_result":
			use := uses[b.ToolUseID]
			body := oneLine(resultText(b.Content))
			ev := Event{Kind: KindToolResult, Tool: use.name, Text: clip(body, maxLineRunes), IsError: b.IsError, At: e.Timestamp}
			if use.name == "Bash" && testCmdRe.MatchString(bashCommand(use.input)) {
				switch {
				case b.IsError || testFailRe.MatchString(body):
					ev.Outcome = "tests_failed"
				case testPassRe.MatchString(body):
					ev.Outcome = "tests_passed"
				}
			}
			out = append(out, ev)
		case e.Type == "user" && b.Type == "text":
			if t := humanText(b.Text); t != "" {
				out = append(out, Event{Kind: KindUserMessage, Text: clip(t, maxTextRunes), At: e.Timestamp})
			}
		}
	}
	return out
}

// ToolSummary renders a tool call as one short line and, for file-editing
// tools, the paths it changes.
func ToolSummary(name string, input json.RawMessage) (string, []string) {
	var in struct {
		FilePath    string `json:"file_path"`
		NotebookP   string `json:"notebook_path"`
		Path        string `json:"path"`
		Pattern     string `json:"pattern"`
		Command     string `json:"command"`
		Description string `json:"description"`
		URL         string `json:"url"`
		Query       string `json:"query"`
		Prompt      string `json:"prompt"`
	}
	_ = json.Unmarshal(input, &in)
	switch name {
	case "Edit", "MultiEdit", "Write":
		return name + " " + in.FilePath, nonEmpty(in.FilePath)
	case "NotebookEdit":
		return name + " " + in.NotebookP, nonEmpty(in.NotebookP)
	case "Read":
		return "Read " + in.FilePath, nil
	case "Bash":
		d := in.Description
		if d == "" {
			d = in.Command
		}
		return "Bash: " + clip(oneLine(d), maxLineRunes), nil
	case "Grep", "Glob":
		return name + " " + clip(in.Pattern, 80), nil
	case "WebFetch":
		return "WebFetch " + clip(in.URL, 100), nil
	case "WebSearch":
		return "WebSearch " + clip(in.Query, 100), nil
	case "Task", "Agent":
		return name + ": " + clip(oneLine(firstNonEmpty(in.Description, in.Prompt)), maxLineRunes), nil
	}
	return name, nil
}

func bashCommand(input json.RawMessage) string {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(input, &in)
	return in.Command
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []tBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, " ")
}

// humanText returns the genuine user text, or "" for system reminders,
// hook output and empty entries.
func humanText(s string) string {
	s = reminderRe.ReplaceAllString(s, "")
	t := oneLine(s)
	if strings.HasPrefix(t, "<") && strings.Contains(t, "</") && !strings.Contains(t, " ") {
		return ""
	}
	return t
}

// oneLine strips terminal control sequences and collapses all whitespace.
func oneLine(s string) string {
	s = sanitize.StripANSI(s)
	s = controlChar.ReplaceAllString(s, "")
	return strings.TrimSpace(whitespace.ReplaceAllString(s, " "))
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	over := false
	for {
		part, err := br.ReadSlice('\n')
		if !over {
			if len(buf)+len(part) > maxLineBytes {
				over, buf = true, nil
			} else {
				buf = append(buf, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if over {
			return nil, err
		}
		return buf, err
	}
}

// CleanOutputLines is the fallback feed for backends with no structured
// transcript: the last n non-empty lines of PTY output with control sequences
// and rendering noise removed.
func CleanOutputLines(raw []byte, n int) []string {
	if n <= 0 {
		n = DefaultEvents
	}
	n = min(n, MaxEvents)
	cleaned := sanitize.CleanPTYOutput(string(raw))
	var lines []string
	for _, l := range strings.Split(cleaned, "\n") {
		if t := oneLine(l); t != "" {
			lines = append(lines, clip(t, maxLineRunes))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

func stripANSI(s string) string { return sanitize.StripANSI(s) }
