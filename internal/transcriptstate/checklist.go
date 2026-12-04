package transcriptstate

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
)

type StepStatus string

const (
	Pending StepStatus = "pending"
	Current StepStatus = "in_progress"
	Done    StepStatus = "completed"
)

type Step struct {
	Title   string
	Status  StepStatus
	Started time.Time
}

// Checklist tails one recorded conversation. Only its reader goroutine may mutate it.
type Checklist struct {
	Steps   []Step
	file    os.FileInfo
	offset  int64
	taskIDs []string
	calls   map[string]checklistCall
}

type checklistCall struct {
	name  string
	input json.RawMessage
	at    time.Time
}

func (c *Checklist) Read(f *os.File, codex bool) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("checklist transcript is not a regular file")
	}
	if c.file == nil || !os.SameFile(info, c.file) || info.Size() < c.offset ||
		(info.Size() == c.file.Size() && !info.ModTime().Equal(c.file.ModTime())) {
		*c = Checklist{}
	}
	c.file = info
	if c.offset == info.Size() {
		return nil
	}
	data := io.NewSectionReader(f, c.offset, info.Size()-c.offset)
	base := c.offset
	reader := bufio.NewReaderSize(data, 64<<10)
	for {
		line, err := readLine(reader)
		if errors.Is(err, io.EOF) {
			return nil // Leave a partial line for the next poll.
		}
		if err != nil {
			return err
		}
		c.consume(line, codex)
		position, err := data.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		c.offset = base + position - int64(reader.Buffered())
	}
}

func (c *Checklist) consume(raw []byte, codex bool) {
	if codex {
		c.consumeCodex(raw)
		return
	}
	c.consumeClaude(raw)
}

type checklistEntry struct {
	Type        string    `json:"type"`
	Timestamp   time.Time `json:"timestamp"`
	IsSidechain bool      `json:"isSidechain"`
	Message     struct {
		Content []struct {
			Type      string          `json:"type"`
			Name      string          `json:"name"`
			ID        string          `json:"id"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			IsError   bool            `json:"is_error"`
		} `json:"content"`
	} `json:"message"`
	ToolResult json.RawMessage `json:"toolUseResult"`
}

func (c *Checklist) consumeClaude(raw []byte) {
	if len(c.calls) == 0 && !bytes.Contains(raw, []byte("TodoWrite")) &&
		!bytes.Contains(raw, []byte("TaskCreate")) && !bytes.Contains(raw, []byte("TaskUpdate")) {
		return
	}
	var entry checklistEntry
	if json.Unmarshal(raw, &entry) != nil || entry.IsSidechain {
		return
	}
	for _, block := range entry.Message.Content {
		switch {
		case entry.Type == "assistant" && block.Type == "tool_use":
			switch block.Name {
			case "TodoWrite":
				c.replace(block.Input, false, entry.Timestamp)
			case "TaskCreate", "TaskUpdate":
				if c.calls == nil {
					c.calls = make(map[string]checklistCall)
				}
				c.calls[block.ID] = checklistCall{block.Name, block.Input, entry.Timestamp}
			}
		case entry.Type == "user" && block.Type == "tool_result":
			call, ok := c.calls[block.ToolUseID]
			delete(c.calls, block.ToolUseID)
			if ok && !block.IsError {
				c.applyClaudeTask(call, entry.ToolResult)
			}
		}
	}
}

func (c *Checklist) applyClaudeTask(call checklistCall, raw json.RawMessage) {
	var result struct {
		Task struct {
			ID      string `json:"id"`
			Subject string `json:"subject"`
		} `json:"task"`
		Success bool `json:"success"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return
	}
	if call.name == "TaskCreate" && result.Task.ID != "" && !slices.Contains(c.taskIDs, result.Task.ID) {
		if len(c.taskIDs) == 0 {
			c.Steps = nil
		}
		c.taskIDs = append(c.taskIDs, result.Task.ID)
		c.Steps = append(c.Steps, Step{Title: checklistTitle(result.Task.Subject), Status: Pending})
	}
	if call.name != "TaskUpdate" || !result.Success {
		return
	}
	var update struct {
		ID      string     `json:"taskId"`
		Subject string     `json:"subject"`
		Status  StepStatus `json:"status"`
	}
	if json.Unmarshal(call.input, &update) != nil {
		return
	}
	i := slices.Index(c.taskIDs, update.ID)
	if i < 0 {
		return
	}
	if update.Status == "deleted" {
		c.taskIDs = slices.Delete(c.taskIDs, i, i+1)
		c.Steps = slices.Delete(c.Steps, i, i+1)
		return
	}
	step := &c.Steps[i]
	if update.Status != "" && update.Status != step.Status {
		step.Status, step.Started = update.Status, time.Time{}
		if step.Status == Current {
			step.Started = call.at
		}
	}
	if title := checklistTitle(update.Subject); title != "" {
		step.Title = title
	}
}

func (c *Checklist) consumeCodex(raw []byte) {
	if !bytes.Contains(raw, []byte("update_plan")) {
		return
	}
	var entry struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Payload   struct {
			Type      string `json:"type"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &entry) == nil && entry.Type == "response_item" &&
		entry.Payload.Type == "function_call" && entry.Payload.Name == "update_plan" {
		c.replace([]byte(entry.Payload.Arguments), true, entry.Timestamp)
	}
}

type checklistInputStep struct {
	Content string     `json:"content"`
	Step    string     `json:"step"`
	Status  StepStatus `json:"status"`
}

func (c *Checklist) replace(raw []byte, codex bool, at time.Time) {
	var input struct {
		Todos []checklistInputStep `json:"todos"`
		Plan  []checklistInputStep `json:"plan"`
	}
	if json.Unmarshal(raw, &input) != nil {
		return
	}
	items := input.Todos
	if codex {
		items = input.Plan
	}
	if items == nil {
		return
	}
	starts := make(map[string]time.Time)
	for _, step := range c.Steps {
		if step.Status == Current {
			starts[step.Title] = step.Started
		}
	}
	c.taskIDs = nil
	c.Steps = make([]Step, 0, len(items))
	for _, item := range items {
		title := item.Content
		if codex {
			title = item.Step
		}
		title = checklistTitle(title)
		if title == "" {
			continue
		}
		step := Step{Title: title, Status: item.Status}
		switch item.Status {
		case Current:
			step.Started = at
			if started, ok := starts[title]; ok {
				step.Started = started
			}
		case Done:
		default:
			step.Status = Pending
		}
		c.Steps = append(c.Steps, step)
	}
}

func checklistTitle(title string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, oneLine(title))
}
