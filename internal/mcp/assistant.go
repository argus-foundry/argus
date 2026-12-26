package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/assistant"
	"github.com/argus-foundry/argus/internal/config"
)

const (
	maxAssistantMessageBytes = 64 << 10
	maxAssistantLabelRunes   = 200
	maxAssistantLinks        = 20
	maxAssistantLinkBytes    = 2048
)

var assistantToolDefs = []Tool{{
	Name: "assistant_note_send",
	Description: `Send a note or update to an external assistant (for example Lumi) through its configured webhook. The text leaves this machine, so never include credentials or consumer PII.

Omit ` + "`agent`" + ` to use the default assistant. A name without its own target is forwarded to the default assistant to route. Pass ` + "`id`" + ` (the ` + "`ARGUS_TASK_ID`" + ` env var) or ` + "`cwd`" + ` so the note carries your task's project, name, branch and status.`,
	InputSchema: map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"message":  map[string]interface{}{"type": "string", "description": "Note body. Up to 64 KiB."},
			"agent":    map[string]interface{}{"type": "string", "description": "Assistant name. Defaults to the configured default."},
			"title":    map[string]interface{}{"type": "string", "description": "Optional short title."},
			"category": map[string]interface{}{"type": "string", "description": "Optional category."},
			"links":    map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "Optional URLs or references, up to 20."},
			"id":       map[string]interface{}{"type": "string", "description": "Caller's task ID."},
			"cwd":      map[string]interface{}{"type": "string", "description": "Working directory; used when id is omitted."},
		},
		"required": []string{"message"},
	},
}}

// SetAssistants wires assistant_note_send. Config is re-read on every call, so Settings edits need no restart.
func (s *Server) SetAssistants(store TodoConfigStore) {
	s.assistantConfig = store
}

func (s *Server) assistantToolsActive() bool {
	return s.assistantConfig != nil && len(s.assistantConfig.Config().Assistants.Targets) > 0
}

func (s *Server) toolAssistantNoteSend(id interface{}, args json.RawMessage) *Response {
	var p struct {
		Message  string   `json:"message"`
		Agent    string   `json:"agent"`
		Title    string   `json:"title"`
		Category string   `json:"category"`
		Links    []string `json:"links"`
		ID       string   `json:"id"`
		Cwd      string   `json:"cwd"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return toolError(id, "invalid arguments: message, agent, title and category are strings and links is an array of strings")
	}
	var cfg config.Config
	if s.assistantConfig != nil {
		cfg = s.assistantConfig.Config()
	}
	name, agentName, target, err := cfg.Assistants.Resolve(p.Agent)
	if err != nil {
		return toolError(id, err.Error())
	}
	switch {
	case strings.TrimSpace(p.Message) == "":
		return toolError(id, "message is required")
	case len(p.Message) > maxAssistantMessageBytes:
		return toolError(id, fmt.Sprintf("message exceeds %d bytes", maxAssistantMessageBytes))
	case len([]rune(p.Title)) > maxAssistantLabelRunes || len([]rune(p.Category)) > maxAssistantLabelRunes:
		return toolError(id, fmt.Sprintf("title and category are limited to %d characters", maxAssistantLabelRunes))
	case len(p.Links) > maxAssistantLinks:
		return toolError(id, fmt.Sprintf("links is limited to %d entries", maxAssistantLinks))
	}
	for _, l := range p.Links {
		if strings.TrimSpace(l) == "" || len(l) > maxAssistantLinkBytes {
			return toolError(id, fmt.Sprintf("each link must be non-empty and at most %d bytes", maxAssistantLinkBytes))
		}
	}

	note := assistant.Note{
		Agent: agentName, Message: p.Message, Title: p.Title, Category: p.Category, Links: p.Links,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}
	// An explicit id must exist; an unmatched cwd just sends without task metadata.
	if s.taskDB != nil && (p.ID != "" || p.Cwd != "") {
		t, terr := s.resolveTask(p.ID, p.Cwd)
		switch {
		case terr == nil:
			note.TaskID, note.TaskName, note.Project = t.ID, t.Name, t.Project
			note.Branch, note.Status = t.Branch, t.Status.String()
		case p.ID != "":
			return toolError(id, terr.Error())
		}
	}

	token := target.Secret
	if config.IsSecretReference(token) {
		v, ok := agent.Resolve(cfg.Secrets, token)
		if !ok || v == "" {
			return toolError(id, fmt.Sprintf("could not resolve the secret for assistant %q", name))
		}
		token = v
	}

	status, err := assistant.Send(context.Background(), target, token, note)
	if err != nil {
		slog.Warn("[assistant] send failed", "target", name, "task", note.TaskID, "status", status, "err", err) //nolint:gosec // G706: slog encodes attributes
		return toolError(id, fmt.Sprintf("send to assistant %q failed: %v", name, err))
	}
	slog.Info("[assistant] note sent", "target", name, "task", note.TaskID, "status", status, "bytes", len(p.Message)) //nolint:gosec // G706: slog encodes attributes
	return toolResult(id, fmt.Sprintf("Sent note to assistant %q (agent=%q, HTTP %d).", name, agentName, status))
}
