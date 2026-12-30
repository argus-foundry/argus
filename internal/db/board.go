package db

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
)

var (
	ErrHeraBoardInvalid  = errors.New("board: invalid item or coordinator")
	ErrHeraBoardNotFound = errors.New("board: open item not found for coordinator")
	ErrHeraBoardConflict = errors.New("board: item changed since expected revision")
	ErrHeraBoardResolved = errors.New("board: item already resolved")
)

// HeraBoardItem is a curated human attention item, owned by a durable role.
type HeraBoardItem struct {
	Task     *HeraBoardTask `json:"task,omitempty"`
	Blocking bool           `json:"blocking"`
	// Blocker is IsBlocker as of projection, so clients never re-derive it.
	Blocker bool `json:"blocker,omitempty"`
	// KindQuiet is set when the item's kind definition is quiet.
	KindQuiet        bool                `json:"-"`
	Trigger          string              `json:"trigger"`
	TriggerPending   bool                `json:"trigger_pending"`
	Command          string              `json:"command"`
	Structured       *HeraBoardStructure `json:"structured"`
	ResolutionChoice string              `json:"resolution_choice"`
	// SentBack is set while the human has returned an action or todo to its
	// agent. It is not done and never counts as resolved.
	SentBack         *HeraBoardSentBack `json:"sent_back,omitempty"`
	ID               int64              `json:"id"`
	RoleID           int64              `json:"role_id"`
	Kind             string             `json:"kind"`
	Subject          string             `json:"subject"`
	Body             string             `json:"body"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	Read             bool               `json:"read"`
	DeferredAt       *time.Time         `json:"deferred_at"`
	StartedAt        *time.Time         `json:"started_at,omitempty"`
	Resolved         bool               `json:"resolved"`
	ResolvedBy       string             `json:"resolved_by"`
	ResolutionNote   string             `json:"resolution_note"`
	ResidentApproval bool               `json:"resident_approval,omitempty"`
	// ApprovalState is the resident approval state (pending, approved,
	// consumed, denied, stale, expired, withdrawn, superseded); empty for an
	// ordinary item.
	ApprovalState string `json:"approval_state,omitempty"`
}

// CheckBoardContent validates a built-in kind and its authored text.
func CheckBoardContent(kind, subject, body string) error {
	if kind != "decision" && kind != "fyi" && kind != "action" && kind != "todo" {
		return fmt.Errorf("%w: kind %q: must be decision, fyi, action, todo, task or a namespace/name kind", ErrHeraBoardInvalid, kind)
	}
	return CheckBoardText(subject, body)
}

// CheckBoardText validates the subject and body every board item carries.
func CheckBoardText(subject, body string) error {
	switch {
	case strings.TrimSpace(subject) == "":
		return fmt.Errorf("%w: subject: required", ErrHeraBoardInvalid)
	case len(subject) > 240:
		return fmt.Errorf("%w: subject: at most 240 bytes, got %d", ErrHeraBoardInvalid, len(subject))
	case strings.ContainsFunc(subject, unicode.IsControl):
		return fmt.Errorf("%w: subject: control characters, including newlines, are not allowed", ErrHeraBoardInvalid)
	case len(body) > 64*1024:
		return fmt.Errorf("%w: body: at most 64 KiB, got %d bytes", ErrHeraBoardInvalid, len(body))
	}
	return nil
}

// PublishHeraBoardChanged emits the Argus event after a board change.
func (d *DB) PublishHeraBoardChanged(roleID, itemID int64, op string, count int) {
	var taskID string
	d.mu.Lock()
	_ = d.conn.QueryRow(`SELECT argus_task_id FROM hera_bindings WHERE role_id=? ORDER BY (ended_at IS NULL) DESC, id DESC LIMIT 1`, roleID).Scan(&taskID)
	d.mu.Unlock()
	events.Emit(model.EventTypeHeraBoardChanged, taskID, map[string]any{
		"role_id": roleID, "item_id": itemID, "unread_count": count, "operation": op,
	})
}

// PendingHeraBoardNotices is the durable board outbox. Leave unbound notices
// pending until a binding exists, and never deliver already-read mail.
func (d *DB) PendingHeraBoardNotices() ([]*HeraMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.conn.Query(`SELECT id, from_role_id, to_role_id, body, tldr, in_reply_to, sent_at, read_at, delivery_mode, delivered_at, board_attachments
 FROM hera_messages WHERE from_role_id=to_role_id AND read_at IS NULL
 AND delivery_mode IN ('pending','queued_no_binding')
 AND EXISTS (SELECT 1 FROM hera_bindings WHERE role_id=to_role_id AND ended_at IS NULL)
 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*HeraMessage
	for rows.Next() {
		m, err := scanHeraMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
