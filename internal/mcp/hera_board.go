package mcp

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

type boardStore interface {
	PostHeraBoardItem(int64, string, string, string, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	UpdateHeraBoardItem(int64, int64, string, string, string, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	ResolveHeraBoardItem(int64, int64, string, string) error
	ListHeraBoardItems(int64, bool) ([]*db.HeraBoardItem, error)
}

type taskBoardStore interface {
	HeraTaskBoard(string) (*db.HeraBinding, error)
	HeraTaskBoardInbox(string) (*db.HeraBinding, error)
	PostHeraTaskBoardItem(string, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
}

func (s *Server) resolveBoardCaller(cwd, orchestrator, scope string, inbox bool) (*callerRoleResult, error) {
	if scope != "" && (scope != "task" || orchestrator != "") {
		return nil, fmt.Errorf("scope must be task and cannot be combined with orchestrator")
	}
	if scope == "" {
		caller, err := s.resolveCallerRole(cwd, orchestrator)
		if !errors.Is(err, errHeraUnbound) || orchestrator != "" {
			return caller, err
		}
	}
	store, ok := s.heraStore.(taskBoardStore)
	if !ok {
		return nil, errHeraUnbound
	}
	task, err := s.resolveTask("", cwd)
	if err != nil {
		return nil, err
	}
	binding, err := store.HeraTaskBoard(task.ID)
	if inbox && scope == "task" {
		binding, err = store.HeraTaskBoardInbox(task.ID)
	}
	if errors.Is(err, db.ErrHeraNotFound) {
		if inbox {
			return nil, errHeraUnbound
		}
		if scope == "task" || task.Archived || task.Kind != "" {
			return nil, db.ErrHeraBoardNotFound
		}
		return &callerRoleResult{task: task}, nil
	}
	if err != nil {
		return nil, err
	}
	role, err := s.heraStore.HeraRole(binding.RoleID)
	if err != nil {
		return nil, err
	}
	return &callerRoleResult{task: task, role: role, binding: binding}, nil
}

func (s *Server) resolveBoardInbox(cwd, orchestrator, scope string) (*callerRoleResult, error) {
	return s.resolveBoardCaller(cwd, orchestrator, scope, true)
}

type boardMetadataStore interface {
	PostHeraBoardItemWithMetadata(int64, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	UpdateHeraBoardItemWithMetadata(int64, int64, string, string, string, db.HeraBoardMetadataPatch, ...*db.HeraBoardStructure) (*db.HeraBoardItem, error)
	ResolveHeraBoardWorkItem(int64, int64, string, string) error
}

const boardKindGuidance = " Use decision for a choice, fyi for information, action for a step only Aaron can perform (explicit blocking true when stuck now, false for later), and todo for future team work Aaron need not act on. Board todo is unrelated to Things 3 todo_* tools. For action/todo use trigger text and trigger_pending; a supplied trigger defaults pending on post. Coordinators verify triggers and explicitly set trigger_pending=false; pending items and all board todos stay visible but do not ring human attention. Actions support an exact copyable command/step as data, never executed. Blocking actions sort first. Human deferred_at hides an item and suppresses attention; updates preserve it. Only Aaron can defer or restore it. Only Aaron starts a board todo. When the inbox says 'Aaron said start todo #N', inspect that todo (started_at) and existing work, then dispatch the approved work. Resolve an action as done and a board todo as done or dropped when settled, with optional note; omitted outcome defaults done. A started todo keeps its kind. Metadata omitted on update is preserved; incompatible metadata clears on kind change."

// boardBodyGuidance tells coordinators how to author a board body; the TUI
// renders newlines, bullets, nested bullets, numbered items and **bold**.
const boardBodyGuidance = "Format every body for scanning: open with one short sentence naming the ask or outcome, then a blank line, then one fact or option per `- **Label:** detail` bullet (indent two spaces for `  - ` sub-bullets; `1. ` for ordered steps). For decisions with distinct options, use 2-4 structured options with id, label, summary, upside and downside. Always supply recommended and reason; body states only the situation. Tell Aaron to press o on the board to answer the round. One Aaron (board) summary message records the already-resolved answers; act on them and follow up on Still open ids. Something else requires a note, which is the answer. Omitted update options preserves structure; options: [] clears it. Put each link or PR URL on its own bullet. Never write a wall of prose."

const boardAnnotationGuidance = " Feedback includes COMMENT and DELETION annotations with quoted text and comments: address every annotation. DELETION is a suggestion, never an applied board edit; comment-only decisions remain open. Retrieve full shortened feedback at authenticated GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id} through the API proxy (master/device only, never a page session). Keep settled follow-up reflected on the board."

func boardToolDefs() []Tool {
	var out []Tool
	for _, verb := range []string{"post", "update", "resolve", "list"} {
		required := []string{"cwd"}
		switch verb {
		case "post":
			required = append(required, "kind", "subject", "body")
		case "update":
			required = append(required, "id", "kind", "subject", "body")
		case "resolve":
			required = append(required, "id")
		}
		out = append(out, Tool{Name: "hera_board_" + verb, Description: "Human attention board: " + verb + " items owned by your task or coordinator role. A standalone task creates its board on the first successful post. Use scope=task to select a task board separately from a team. Put things needing Aaron's decision or attention on your board instead of only in chat. Rewrite an item when newer information supersedes it; resolve when settled, including after Aaron replies and follow-up concludes. Material edits mark unread. update replaces kind, subject and body; list defaults to open items and supports an optional kind filter. Body format: " + boardBodyGuidance + boardAnnotationGuidance + boardKindGuidance, InputSchema: map[string]interface{}{
			"type": "object", "required": required, "properties": map[string]interface{}{
				"cwd": map[string]string{"type": "string"}, "orchestrator": map[string]string{"type": "string"}, "scope": boardScopeSchema(), "id": map[string]string{"type": "integer"},
				"options":     map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"id", "label"}, "properties": map[string]any{"id": map[string]string{"type": "string"}, "label": map[string]string{"type": "string"}, "summary": map[string]string{"type": "string"}, "upside": map[string]string{"type": "string"}, "downside": map[string]string{"type": "string"}}}},
				"recommended": map[string]string{"type": "string"}, "reason": map[string]string{"type": "string"},
				"kind": map[string]interface{}{"type": "string", "enum": []string{"decision", "fyi", "action", "todo"}}, "subject": map[string]string{"type": "string"}, "body": map[string]string{"type": "string"}, "note": map[string]string{"type": "string"}, "include_resolved": map[string]string{"type": "boolean"},
				"blocking":        map[string]any{"type": "boolean", "description": "Action only; required on action posts. True blocks work now; false is for later."},
				"trigger":         map[string]any{"type": "string", "maxLength": 1024, "description": "Action/todo condition; optional, empty clears. Limit 1024 UTF-8 bytes."},
				"trigger_pending": map[string]any{"type": "boolean", "description": "Action/todo explicit readiness gate; true requires trigger and cannot be blocking."},
				"command":         map[string]any{"type": "string", "maxLength": 16384, "description": "Action-only exact copyable command or human step; never executed. Limit 16 KiB UTF-8."},
				"outcome":         map[string]any{"type": "string", "enum": []string{"done", "dropped"}, "description": "Resolve only; action done, board todo done/dropped. Default done."},
			},
		}})
	}
	return out
}

func boardScopeSchema() map[string]any {
	return map[string]any{"type": "string", "enum": []string{"task"}, "description": "Select the current task's own board or board inbox. Omit orchestrator when using this option."}
}

func (s *Server) toolHeraBoard(id interface{}, args json.RawMessage, verb string) *Response {
	if !s.heraEnabled() {
		return toolError(id, "hera not configured")
	}
	var p boardToolParams
	if err := json.Unmarshal(args, &p); err != nil {
		return toolError(id, "invalid board arguments")
	}
	if p.Cwd == "" {
		return toolError(id, "cwd is required")
	}
	caller, err := s.resolveBoardCaller(p.Cwd, p.Orchestrator, p.Scope, false)
	if err != nil {
		return toolError(id, err.Error())
	}
	if caller.role != nil && caller.role.Kind != db.HeraKindCoordinator {
		// The builtin hera-remind-me skill matches this exact text to detect a
		// worker/freelance caller and relay via hera_send; reword both together.
		return toolError(id, "board tools require a coordinator binding; report to your coordinator")
	}
	store, ok := s.heraStore.(boardStore)
	if !ok {
		return toolError(id, "board store unavailable")
	}
	if verb == "list" && p.Kind != "" && p.Kind != "decision" && p.Kind != "fyi" && p.Kind != "action" && p.Kind != "todo" {
		return toolError(id, "invalid board kind")
	}
	if caller.role == nil && verb != "post" {
		if verb == "list" {
			return toolResult(id, "[]")
		}
		return toolError(id, db.ErrHeraBoardNotFound.Error())
	}
	var structure []*db.HeraBoardStructure
	if p.Options != nil {
		var v *db.HeraBoardStructure
		if len(*p.Options) > 0 {
			v = &db.HeraBoardStructure{Options: *p.Options}
		}
		if v != nil {
			if p.Recommended != nil {
				v.Recommended = *p.Recommended
			}
			if p.Reason != nil {
				v.Reason = *p.Reason
			}
		}
		structure = append(structure, v)
	} else if p.Recommended != nil || p.Reason != nil {
		if caller.role == nil {
			return toolError(id, "recommendation requires options")
		}
		items, e := store.ListHeraBoardItems(caller.role.ID, false)
		if e != nil {
			return toolError(id, "board unavailable")
		}
		var v *db.HeraBoardStructure
		for _, i := range items {
			if i.ID == p.ID && i.Structured != nil {
				copy := *i.Structured
				v = &copy
			}
		}
		if v == nil {
			return toolError(id, "recommendation requires options")
		}
		if p.Recommended != nil {
			v.Recommended = *p.Recommended
		}
		if p.Reason != nil {
			v.Reason = *p.Reason
		}
		structure = append(structure, v)
	}
	var result any
	patch := db.HeraBoardMetadataPatch{Blocking: p.Blocking, Trigger: p.Trigger, TriggerPending: p.TriggerPending, Command: p.Command}
	metadata := p.Blocking != nil || p.Trigger != nil || p.TriggerPending != nil || p.Command != nil || p.Kind == "action" || p.Kind == "todo"
	workStore, workOK := s.heraStore.(boardMetadataStore)
	if metadata && (verb == "post" || verb == "update") && !workOK {
		return toolError(id, "board metadata store unavailable")
	}
	var roleID int64
	if caller.role != nil {
		roleID = caller.role.ID
	}
	switch verb {
	case "post":
		if caller.role == nil {
			var item *db.HeraBoardItem
			item, err = s.heraStore.(taskBoardStore).PostHeraTaskBoardItem(caller.task.ID, p.Kind, p.Subject, p.Body, patch, structure...)
			if err == nil {
				roleID, result = item.RoleID, item
			}
		} else if metadata {
			result, err = workStore.PostHeraBoardItemWithMetadata(roleID, p.Kind, p.Subject, p.Body, patch, structure...)
		} else {
			result, err = store.PostHeraBoardItem(roleID, p.Kind, p.Subject, p.Body, structure...)
		}
	case "update":
		if metadata {
			result, err = workStore.UpdateHeraBoardItemWithMetadata(caller.role.ID, p.ID, p.Kind, p.Subject, p.Body, patch, structure...)
		} else {
			result, err = store.UpdateHeraBoardItem(caller.role.ID, p.ID, p.Kind, p.Subject, p.Body, structure...)
		}
	case "resolve":
		if p.Outcome != "" {
			if !workOK {
				return toolError(id, "board completion store unavailable")
			}
			err = workStore.ResolveHeraBoardWorkItem(caller.role.ID, p.ID, p.Outcome, p.Note)
		} else {
			err = store.ResolveHeraBoardItem(caller.role.ID, p.ID, "agent", p.Note)
		}
		result = "resolved"
	case "list":
		var items []*db.HeraBoardItem
		items, err = store.ListHeraBoardItems(caller.role.ID, p.IncludeResolved)
		if p.Kind != "" {
			filtered := make([]*db.HeraBoardItem, 0)
			for _, i := range items {
				if i.Kind == p.Kind {
					filtered = append(filtered, i)
				}
			}
			items = filtered
		}
		result = items
	}
	if err != nil {
		uxlog.Log("[board] MCP %s failed role=%d: %v", verb, roleID, err)
		return toolError(id, err.Error())
	}
	uxlog.Log("[board] MCP %s succeeded role=%d", verb, roleID)
	raw, err := json.Marshal(result)
	if err != nil {
		return toolError(id, err.Error())
	}
	return toolResult(id, string(raw))
}

type boardToolParams struct {
	Cwd             string                `json:"cwd"`
	Orchestrator    string                `json:"orchestrator"`
	Scope           string                `json:"scope"`
	ID              int64                 `json:"id"`
	Kind            string                `json:"kind"`
	Subject         string                `json:"subject"`
	Body            string                `json:"body"`
	Note            string                `json:"note"`
	IncludeResolved bool                  `json:"include_resolved"`
	Options         *[]db.HeraBoardOption `json:"options"`
	Recommended     *string               `json:"recommended"`
	Reason          *string               `json:"reason"`
	Blocking        *bool                 `json:"blocking"`
	Trigger         *string               `json:"trigger"`
	TriggerPending  *bool                 `json:"trigger_pending"`
	Command         *string               `json:"command"`
	Outcome         string                `json:"outcome"`
}
