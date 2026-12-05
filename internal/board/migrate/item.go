package migrate

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/takk/client"
)

const (
	assignee = "argus"
	taskKind = "argus/task"
)

type kindDefinition struct {
	Version int    `json:"version"`
	Initial string `json:"initial"`
}

func takkKind(kind string) string {
	if kind == db.HeraBoardKindTask {
		return taskKind
	}
	return kind
}

func historicalOutcome(i db.HeraBoardItem, feedbackAction string) (string, error) {
	if !i.Resolved {
		return "", nil
	}
	switch i.Kind {
	case "decision":
		if i.ResolutionChoice != "" && i.ResolvedBy != "task_archive" {
			return "answer", nil
		}
		return "dismiss", nil
	case "fyi":
		if feedbackAction == "comment_and_dismiss" {
			return feedbackAction, nil
		}
		return "dismiss", nil
	case "action":
		if i.ResolutionChoice == "dropped" && i.ResolvedBy == "task_archive" {
			// The action preset has no drop transition. Preserve the archived
			// outcome in Choice without recording a completion that never occurred.
			return "", nil
		}
		if i.ResolutionChoice == "done" {
			return "done", nil
		}
	case "todo", db.HeraBoardKindTask:
		if i.ResolutionChoice == "done" || i.ResolutionChoice == "dropped" {
			return i.ResolutionChoice, nil
		}
	}
	return "", fmt.Errorf("unsupported resolved %s choice %q", i.Kind, i.ResolutionChoice)
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	at := t.UTC()
	return &at
}

func historicalItem(i db.LegacyBoardItem, boardID int64, kinds map[string]kindDefinition, action, humanID string) (client.Item, error) {
	key := takkKind(i.Kind)
	kind, ok := kinds[key]
	if !ok {
		return client.Item{}, fmt.Errorf("missing Takk definition for %s", i.Kind)
	}
	state := kind.Initial
	if i.Resolved {
		state = "resolved"
	} else if i.Kind == "todo" && i.StartedAt != nil {
		state = "started"
	}
	outcome, err := historicalOutcome(i.HeraBoardItem, action)
	if err != nil {
		return client.Item{}, err
	}
	var resolver client.Role
	updatedBy := assignee
	switch i.ResolvedBy {
	case "human":
		resolver, updatedBy = client.Human, humanID
	case "agent":
		resolver = client.Agent
	}
	f, err := historicalFields(i)
	if err != nil {
		return client.Item{}, err
	}
	return client.Item{
		ID: i.ID, BoardID: boardID, Kind: key, KindVersion: kind.Version, Subject: i.Subject, Body: i.Body,
		Fields: f, State: state, Terminal: i.Resolved, Revision: 1, Read: i.Read,
		CreatedAt: i.CreatedAt.UTC(), UpdatedAt: i.UpdatedAt.UTC(), DeferredAt: utcPtr(i.DeferredAt), StartedAt: utcPtr(i.StartedAt),
		Author: assignee, AuthorPrincipal: assignee, Assignee: assignee, UpdatedBy: updatedBy, UpdatedByPrincipal: updatedBy,
		ResolvedBy: i.ResolvedBy, ResolvedByRole: resolver, Outcome: outcome, Choice: i.ResolutionChoice, Note: i.ResolutionNote,
	}, nil
}

func historicalFields(i db.LegacyBoardItem) (map[string]json.RawMessage, error) {
	var values map[string]any
	switch i.Kind {
	case "decision":
		if i.Structured != nil {
			values = map[string]any{"options": i.Structured}
		}
	case "action", "todo":
		values = map[string]any{"trigger_pending": i.TriggerPending}
		if i.Kind == "action" {
			values["blocking"] = i.Blocking
		}
		if i.Command != "" {
			values["command"] = i.Command
		}
		if i.Trigger != "" {
			values["trigger"] = i.Trigger
		}
	case db.HeraBoardKindTask:
		return board.HistoricalTaskFields(i.TaskData, i.TaskEvidence, i.UpdatedAt, i.Resolved)
	}
	if len(values) == 0 {
		return nil, nil
	}
	fields := make(map[string]json.RawMessage, len(values))
	for k, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		fields[k] = raw
	}
	return fields, nil
}

func historicalReceipt(r db.HeraBoardFYIActionReceipt, boardID int64, kinds map[string]kindDefinition, humanID string) (client.ImportReceipt, error) {
	snapshot, err := historicalItem(db.LegacyBoardItem{HeraBoardItem: *r.Item}, boardID, kinds, r.Action, humanID)
	if err != nil {
		return client.ImportReceipt{}, err
	}
	fingerprint, err := hex.DecodeString(r.Fingerprint)
	if err != nil {
		return client.ImportReceipt{}, fmt.Errorf("decode fingerprint: %w", err)
	}
	receipt := client.Receipt{
		ActionID: r.ActionID, OriginalRevision: 1, OriginalUpdatedAt: r.ExpectedUpdatedAt.UTC(), Action: r.Action,
		Result: r.Outcome, Item: snapshot, Choice: r.Choice, Note: r.Note, PrincipalID: humanID, Actor: humanID,
		RelayedBy: assignee, At: r.CreatedAt.UTC(),
	}
	for _, a := range r.Annotations {
		receipt.Annotations = append(receipt.Annotations, client.Annotation(a))
	}
	for _, a := range r.AnnotationOutcomes {
		receipt.AnnotationOutcomes = append(receipt.AnnotationOutcomes, client.AnnotationOutcome(a))
	}
	return client.ImportReceipt{Receipt: receipt, Fingerprint: fingerprint}, nil
}
