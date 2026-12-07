package boardhint

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

// codexTail bounds how much of a rollout's end is read, matching the mod's
// transcript bound.
const codexTail = 16 << 20

var (
	boardWrite = regexp.MustCompile(`(^|_)board_(post|update)$`)
	hintedLine = regexp.MustCompile(`Consider using the \S+ board if it makes sense`)
)

type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type      string          `json:"type"`
		Reason    string          `json:"reason"`
		Name      string          `json:"name"`
		CallID    string          `json:"call_id"`
		Arguments string          `json:"arguments"`
		Output    json.RawMessage `json:"output"`
		Item      *struct {
			Type    string `json:"type"`
			Tool    string `json:"tool"`
			Status  string `json:"status"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Result *struct {
				IsError  bool `json:"isError"`
				IsErrorS bool `json:"is_error"`
			} `json:"result"`
		} `json:"item"`
	} `json:"payload"`
}

// codexState walks a rollout's rows in order.
type codexState struct {
	h         History
	spoke     time.Time
	first     time.Time
	starting  bool
	asked     string
	finalText string
	questions map[string]bool
}

func (s *codexState) personSpoke(at time.Time) {
	if !at.IsZero() {
		s.spoke = at
	}
	s.h.AutomatedTurns, s.h.Posted, s.h.Hinted = 0, false, false
	s.starting, s.asked, s.finalText = false, "", ""
}

// worked marks agent activity, which turns a pending automated message into a
// counted turn.
func (s *codexState) worked() {
	if s.starting {
		s.starting = false
		s.h.AutomatedTurns++
		s.asked = ""
	}
}

func (s *codexState) row(r *codexLine, at time.Time) {
	p := &r.Payload
	switch {
	case r.Type == "event_msg" && p.Type == "task_started":
		s.h.Running = true
	case r.Type == "event_msg" && p.Type == "task_complete":
		s.h.Running = false
	case r.Type == "event_msg" && p.Type == "turn_aborted":
		s.h.Running = false
		if p.Reason == "interrupted" {
			s.personSpoke(at)
		}
	case r.Type == "event_msg" && p.Type == "item_completed" && p.Item != nil:
		var parts []string
		for _, c := range p.Item.Content {
			parts = append(parts, c.Text)
		}
		text := strings.Join(parts, "\n")
		switch p.Item.Type {
		case "UserMessage":
			if !IsArgusNotice(text) {
				s.personSpoke(at)
				return
			}
			s.starting = true
			s.h.Hinted = s.h.Hinted || hintedLine.MatchString(text)
		case "AgentMessage":
			s.worked()
			s.finalText = text
		case "McpToolCall":
			s.worked()
			s.finalText = ""
			failed := p.Item.Status != "completed" || (p.Item.Result != nil && (p.Item.Result.IsError || p.Item.Result.IsErrorS))
			if !failed && boardWrite.MatchString(p.Item.Tool) {
				s.h.Posted = true
			}
		case "CommandExecution", "FileChange":
			s.worked()
			s.finalText = ""
		}
	case r.Type == "response_item" && p.Type == "function_call" && strings.HasPrefix(p.Name, "request_user_input"):
		s.worked()
		var args struct {
			Questions []struct {
				Question string `json:"question"`
				Title    string `json:"title"`
			} `json:"questions"`
		}
		if json.Unmarshal([]byte(p.Arguments), &args) != nil || len(args.Questions) == 0 {
			return
		}
		s.asked = args.Questions[0].Question
		if s.asked == "" {
			s.asked = args.Questions[0].Title
		}
		s.finalText = ""
		s.questions[p.CallID] = true
	case r.Type == "response_item" && p.Type == "function_call_output" && s.questions[p.CallID]:
		// A blocking question's output carries the person's answers; an async
		// one only acknowledges, and its answer arrives as a message.
		if bytes.Contains(p.Output, []byte("answers")) {
			s.personSpoke(at)
		}
	}
}

// ReadCodex reads a Codex rollout of the given size. Rows it does not
// recognise are ignored.
func ReadCodex(r io.ReaderAt, size int64) (History, error) {
	start := max(size-codexTail, 0)
	buf := make([]byte, size-start)
	n, err := r.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return History{}, err
	}
	buf = buf[:n]
	if start > 0 {
		// The window opens mid-line: drop the partial first line.
		_, buf, _ = bytes.Cut(buf, []byte{'\n'})
	}
	s := codexState{questions: map[string]bool{}}
	for len(buf) > 0 {
		var raw []byte
		raw, buf, _ = bytes.Cut(buf, []byte{'\n'})
		var row codexLine
		if json.Unmarshal(raw, &row) != nil {
			// Payload shapes vary by row type; a row that does not fit, or one
			// Codex is still writing, is skipped.
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, row.Timestamp)
		if s.first.IsZero() {
			s.first = at
		}
		s.row(&row, at)
	}
	s.h.AwaySince = s.spoke
	if s.h.AwaySince.IsZero() {
		s.h.AwaySince = s.first
	}
	s.h.Question = s.asked
	if s.h.Question == "" {
		s.h.Question = trailingQuestion(s.finalText)
	}
	return s.h, nil
}
