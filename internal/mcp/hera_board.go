package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

func (s *Server) resolveBoardCaller(cwd, orchestrator, scope string, inbox, posting bool) (*callerRoleResult, error) {
	if scope != "" && (scope != "task" || orchestrator != "") {
		return nil, fmt.Errorf("scope must be task and cannot be combined with orchestrator")
	}
	if scope == "" {
		caller, err := s.resolveCallerRole(cwd, orchestrator)
		if !errors.Is(err, errHeraUnbound) || orchestrator != "" {
			return caller, err
		}
	}
	store := s.board
	if store == nil {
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
		if (scope == "task" && !posting) || task.Archived || task.Kind != "" {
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
	return s.resolveBoardCaller(cwd, orchestrator, scope, true, false)
}

const boardKindGuidance = " Aaron manages the kinds in Takk Settings (guidance, on/off, custom kinds): call hera_board_kinds before choosing a kind and do not treat decision, fyi, action, todo and task as the full list. For the built-in kinds: use decision for a choice Aaron needs to make now, fyi for information, action for a step only Aaron can perform (blocking true when stuck now, false for later), todo for an Aaron-owned follow-up or choice to revisit, and task for work owned by the team or the standalone task at any stage. Tasks stay quiet even when blocked on Aaron. Post a separate action or decision when he needs to act. Board todos are separate from Things 3 todo_* tools. Actions and todos accept trigger text and trigger_pending. A supplied trigger defaults pending on post, except on a blocking action where it only describes the work; coordinators verify the condition and explicitly set trigger_pending=false. Aaron can defer or restore a decision, FYI, action or todo. Resolve actions as done and todos or tasks as done or dropped. Aaron can send an action or an unstarted todo back with a reason: it is NOT done (a todo was not started) and waits on you. Rewrite it with hera_board_update (which returns it to him), replace it, or withdraw it with outcome dropped; never resolve it as done unless the work was really carried out. Aaron can select Start it for an open todo. When he does, check the todo and existing work, then carry out the approved work. A dropped Task requires a nonblank note. Omitted outcome defaults to done."

// boardBodyGuidance tells coordinators how to author a board body; the TUI
// renders newlines, bullets, nested bullets, numbered items and **bold**.
const boardBodyGuidance = "Format every body for scanning: open with one short sentence naming the ask or outcome, then a blank line, then one fact or option per `- **Label:** detail` bullet (indent two spaces for `  - ` sub-bullets; `1. ` for ordered steps). For decisions with distinct options, use 2-4 structured options with id, label, summary, upside and downside. Always supply recommended and reason; body states only the situation. Tell Aaron to press o on the board to answer the round. One Aaron (board) summary message records the already-resolved answers; act on them and follow up on Still open ids. Something else requires a note, which is the answer. Omitted update options preserves structure; options: [] clears it. Put each link or PR URL on its own bullet. Put each shared file's absolute path on its own bullet using the argus-share-files skill. Never write a wall of prose."

const boardAnnotationGuidance = " Feedback includes COMMENT and DELETION annotations with quoted text and comments: address every annotation. DELETION is a suggestion, never an applied board edit; comment-only decisions remain open. Retrieve full shortened feedback at authenticated GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id} through the API proxy (master/device only, never a page session). Keep settled follow-up reflected on the board."

const boardTaskGuidance = " List Tasks with kind=task. Each task lists its authored state, effective state and cached linked evidence. Automatic evidence refresh never resolves a Task. Confirm Done yourself after verifying the outcome and any tracked PR merge."

func boardToolDefs() []Tool {
	var out []Tool
	for _, verb := range []string{"post", "update", "resolve", "list"} {
		required := []string{"cwd"}
		var updateGuidance string
		switch verb {
		case "post":
			required = append(required, "kind", "subject", "body")
		case "update":
			required = append(required, "id")
			updateGuidance = " Supply kind, subject and body for an edit. Use change_note to explain what changed and why. Use reopen_answered with a material edit to ask again and retain the earlier answer as stale. Send only redact_previous with the item ID and scope to redact an existing comparison, including on closed items."
		case "resolve":
			required = append(required, "id")
		}
		properties := map[string]interface{}{
			"cwd": map[string]string{"type": "string"}, "orchestrator": map[string]string{"type": "string"}, "scope": boardScopeSchema(), "id": map[string]string{"type": "integer"},
			"options":     map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"id", "label"}, "properties": map[string]any{"id": map[string]string{"type": "string"}, "label": map[string]string{"type": "string"}, "summary": map[string]string{"type": "string"}, "upside": map[string]string{"type": "string"}, "downside": map[string]string{"type": "string"}}}},
			"recommended": map[string]string{"type": "string"}, "reason": map[string]string{"type": "string"},
			"kind": map[string]interface{}{"type": "string", "description": "A kind that is on for the board: decision, fyi, action, todo, task, or a custom namespace/name kind Aaron created in Takk Settings. Call hera_board_kinds for the live list. Takk rejects unknown, turned-off and deleted kinds and the error says why."}, "subject": map[string]string{"type": "string"}, "body": map[string]string{"type": "string"}, "note": map[string]string{"type": "string"}, "include_resolved": map[string]string{"type": "boolean"},
			"blocking":        map[string]any{"type": "boolean", "description": "Action only; required on action posts. True blocks work now; false is for later."},
			"trigger":         map[string]any{"type": "string", "maxLength": 1024, "description": "Action/todo condition; optional, empty clears. Limit 1024 UTF-8 bytes."},
			"trigger_pending": map[string]any{"type": "boolean", "description": "Action/todo explicit readiness gate; true requires trigger and cannot be blocking. Omitted on post, a trigger means pending unless the action is blocking."},
			"command":         map[string]any{"type": "string", "maxLength": 16384, "description": "Action-only exact copyable command or human step; never executed. Limit 16 KiB UTF-8."},
			"outcome":         map[string]any{"type": "string", "enum": []string{"done", "dropped"}, "description": "Resolve only. Defaults to done, except on a sent-back action or todo, which needs an explicit outcome (dropped withdraws it). dropped applies to todos, tasks and sent-back actions. Task Done requires a confirmed merge if a PR is tracked. Task Dropped requires a nonblank note."},
			"task":            boardTaskSchema(),
		}
		if verb == "update" {
			properties["change_note"] = map[string]string{"type": "string", "description": "Plain text explaining the edit. At most 480 bytes after trimming."}
			properties["reopen_answered"] = map[string]string{"type": "boolean", "description": "Reopen an answered decision with a material edit."}
			properties["redact_previous"] = map[string]string{"type": "boolean", "description": "Redact the previous version and covered Takk history. Use with an edit or by itself."}
		}
		out = append(out, Tool{Name: "hera_board_" + verb, Description: "Human attention board: " + verb + " items owned by your task or coordinator role. A standalone task creates its board on the first successful post. Use scope=task to select a task board separately from a team. Put things needing Aaron's decision or attention on your board instead of only in chat. Rewrite an item when newer information supersedes it; resolve when settled, including after Aaron replies and follow-up concludes. Material edits to human-facing items mark them unread. Tasks track the board owner's work quietly. The list defaults to open items and supports an optional kind filter." + updateGuidance + " Body format: " + boardBodyGuidance + boardAnnotationGuidance + boardKindGuidance + boardTaskGuidance, InputSchema: map[string]interface{}{
			"type": "object", "required": required, "properties": properties,
		}})
	}
	return out
}

func boardKindsToolDef() Tool {
	return Tool{Name: "hera_board_kinds", Description: "List the board kinds that are on right now, read live from Takk: key (pass it as kind to hera_board_post), label, Aaron's guidance on when and how to use each kind, and its authored fields. Aaron manages kinds in Takk Settings, so call this before choosing a kind; the Board kinds section in your orientation is fixed at spawn. Coordinators get their own board's list, a standalone task gets its task board's. Turned-off and deleted kinds are absent.", InputSchema: map[string]interface{}{
		"type": "object", "required": []string{"cwd"}, "properties": map[string]interface{}{
			"cwd": map[string]string{"type": "string"}, "orchestrator": map[string]string{"type": "string"}, "scope": boardScopeSchema(),
		}}}
}

// toolHeraBoardKinds returns the enabled kinds live from Takk. Any hera-bound
// caller may read them (workers relay through their coordinator but should
// know what exists); a caller without a board of its own reads the
// installation-wide list.
func (s *Server) toolHeraBoardKinds(id interface{}, args json.RawMessage) *Response {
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
	store := s.board
	if store == nil {
		return toolError(id, "board store unavailable")
	}
	if board.IsDisabled(store) {
		return toolError(id, board.ErrBoardDisabled.Error())
	}
	caller, err := s.resolveBoardCaller(p.Cwd, p.Orchestrator, p.Scope, false, true)
	if err != nil {
		return toolError(id, err.Error())
	}
	var roleID int64
	if caller.role != nil && caller.role.Kind == db.HeraKindCoordinator {
		roleID = caller.role.ID
	}
	kinds, err := store.HeraBoardKinds(roleID)
	if err != nil {
		uxlog.Log("[board] MCP kinds failed role=%d: %v", roleID, err)
		return toolError(id, err.Error())
	}
	raw, err := json.Marshal(kinds)
	if err != nil {
		return toolError(id, err.Error())
	}
	return toolResult(id, string(raw))
}

func boardTaskSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false,
		"description": "Task post and update only. State is required on post. Omitted fields on update are retained, except the blocker clears on leaving blocked. Set either link to null to clear it.",
		"properties": map[string]any{
			"state": map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "blocked", "ready_to_release", "deferred"}},
			"blocker": map[string]any{"type": []string{"object", "null"}, "additionalProperties": false, "required": []string{"kind", "detail"}, "properties": map[string]any{
				"kind":   map[string]any{"type": "string", "enum": []string{"aaron", "external", "waiting_turn", "stuck"}},
				"detail": map[string]any{"type": "string", "description": "Nonblank single line, at most 240 UTF-8 bytes."},
			}},
			"work_link": map[string]any{"type": []string{"object", "null"}, "additionalProperties": false, "required": []string{"kind", "id"}, "properties": map[string]any{
				"kind": map[string]any{"type": "string", "enum": []string{"role", "plan_node"}},
				"id":   map[string]string{"type": "integer"},
			}},
			"pr_url":      map[string]any{"type": []string{"string", "null"}, "description": "Canonical GitHub pull request URL. Takes precedence over a work link's PR."},
			"allow_no_ci": map[string]any{"type": "boolean", "description": "Explicit override on a ready_to_release task with fresh evidence of an open non-draft PR and no checks on its current head."},
		},
	}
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
	if verb == "update" && p.RedactPrevious && p.Kind == "" &&
		(p.Subject != "" || p.Body != "" || p.ChangeNote != "" || p.ReopenAnswered ||
			p.Options != nil || p.Recommended != nil || p.Reason != nil ||
			p.Blocking != nil || p.Trigger != nil || p.TriggerPending != nil || p.Command != nil || p.Task != nil) {
		return toolError(id, "supply kind, subject and body to redact while editing")
	}
	var task *db.HeraBoardTaskPatch
	if p.Task != nil {
		if p.Kind != db.HeraBoardKindTask || (verb != "post" && verb != "update") || p.Options != nil || p.Recommended != nil || p.Reason != nil {
			return toolError(id, "task fields are only valid for task posts and updates")
		}
		decoder := json.NewDecoder(bytes.NewReader(p.Task))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&task); err != nil || task == nil {
			return toolError(id, "invalid task fields")
		}
	}
	caller, err := s.resolveBoardCaller(p.Cwd, p.Orchestrator, p.Scope, false, verb == "post")
	if err != nil {
		return toolError(id, err.Error())
	}
	if caller.role != nil && caller.role.Kind != db.HeraKindCoordinator {
		// The builtin hera-remind-me skill matches this exact text to detect a
		// worker/freelance caller and relay via hera_send; reword both together.
		return toolError(id, "board tools require a coordinator binding; report to your coordinator")
	}
	store := s.board
	if store == nil {
		return toolError(id, "board store unavailable")
	}
	if verb == "list" && p.Kind != "" && p.Kind != "decision" && p.Kind != "fyi" && p.Kind != "action" && p.Kind != "todo" && p.Kind != db.HeraBoardKindTask && !board.ValidCustomKindKey(p.Kind) {
		return toolError(id, "invalid board kind")
	}
	if caller.role == nil && verb != "post" {
		if verb == "list" {
			if _, err := store.HeraBoardOpenCounts(); err != nil {
				return toolError(id, err.Error())
			}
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
		items, e := store.ListHeraBoardItems(caller.role.ID, verb == "update" && p.ReopenAnswered)
		if e != nil {
			if errors.Is(e, board.ErrBoardDisabled) {
				return toolError(id, e.Error())
			}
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
	patch := db.HeraBoardMetadataPatch{Blocking: p.Blocking, Trigger: p.Trigger, TriggerPending: p.TriggerPending, Command: p.Command, Task: task}
	metadata := p.Blocking != nil || p.Trigger != nil || p.TriggerPending != nil || p.Command != nil || task != nil || p.Kind == "action" || p.Kind == "todo"
	var roleID int64
	if caller.role != nil {
		roleID = caller.role.ID
	}
	switch verb {
	case "post":
		if caller.role == nil {
			var item *db.HeraBoardItem
			item, err = store.PostHeraTaskBoardItem(caller.task.ID, p.Kind, p.Subject, p.Body, patch, structure...)
			if err == nil {
				roleID, result = item.RoleID, item
			}
		} else if metadata {
			result, err = store.PostHeraBoardItemWithMetadata(roleID, p.Kind, p.Subject, p.Body, patch, structure...)
		} else {
			result, err = store.PostHeraBoardItem(roleID, p.Kind, p.Subject, p.Body, structure...)
		}
	case "update":
		patch.ChangeNote, patch.ReopenAnswered, patch.RedactPrevious = p.ChangeNote, p.ReopenAnswered, p.RedactPrevious
		result, err = store.UpdateHeraBoardItemWithMetadata(roleID, p.ID, p.Kind, p.Subject, p.Body, patch, structure...)
	case "resolve":
		if p.Outcome != "" {
			err = store.ResolveHeraBoardWorkItem(caller.role.ID, p.ID, p.Outcome, p.Note)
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
	Task            json.RawMessage       `json:"task"`
	Cwd             string                `json:"cwd"`
	Orchestrator    string                `json:"orchestrator"`
	Scope           string                `json:"scope"`
	ID              int64                 `json:"id"`
	Kind            string                `json:"kind"`
	Subject         string                `json:"subject"`
	Body            string                `json:"body"`
	Note            string                `json:"note"`
	ChangeNote      string                `json:"change_note"`
	ReopenAnswered  bool                  `json:"reopen_answered"`
	RedactPrevious  bool                  `json:"redact_previous"`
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
