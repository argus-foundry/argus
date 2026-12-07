package board

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// KindField is one authored field of a board kind, as agents may supply it.
type KindField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label,omitempty"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Values   []string `json:"values,omitempty"`
}

// Kind is an enabled board kind with the guidance its owner wrote in Takk
// Settings. Key is the value to pass as `kind` to hera_board_post: Argus's own
// task kind is shown as "task".
type Kind struct {
	Key      string      `json:"key"`
	Label    string      `json:"label"`
	Guidance string      `json:"guidance"`
	Fields   []KindField `json:"fields,omitempty"`
}

// ProjectKinds converts Takk's kind list to the agent-facing form. Integration
// fields (only Argus itself writes them) are hidden.
func ProjectKinds(list []client.Kind) []Kind {
	out := make([]Kind, 0, len(list))
	for _, k := range list {
		key := k.Key
		if key == TaskKind {
			key = db.HeraBoardKindTask
		}
		kind := Kind{Key: key, Label: k.Label, Guidance: strings.TrimSpace(k.Purpose)}
		for _, f := range k.Fields {
			if f.IntegrationOnly {
				continue
			}
			kind.Fields = append(kind.Fields, KindField{Key: f.Key, Label: f.Label, Type: string(f.Type), Required: f.Required, Values: f.Values})
		}
		out = append(out, kind)
	}
	return out
}

// HeraBoardKinds reads the kinds that are on for a role's board, live from
// Takk. A zero roleID means the caller has no board yet (a standalone task that
// has not posted): it reads any existing board, since the owner's switches are
// installation-wide.
func (s *takkStore) HeraBoardKinds(roleID int64) ([]Kind, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	boardID, err := s.kindsBoardID(ctx, roleID)
	if err != nil {
		return nil, err
	}
	list, err := s.client.ListKinds(ctx, boardID)
	if err != nil {
		return nil, unavailable("list board kinds", err)
	}
	kinds := ProjectKinds(list.Kinds)
	uxlog.Log("[board] kinds read role=%d board=%d count=%d", roleID, boardID, len(kinds))
	return kinds, nil
}

func (s *takkStore) kindsBoardID(ctx context.Context, roleID int64) (int64, error) {
	if roleID > 0 {
		b, err := s.roleBoard(ctx, roleID, false)
		if err != nil {
			return 0, err
		}
		if b.ID == 0 {
			if b, err = s.roleBoard(ctx, roleID, true); err != nil {
				return 0, err
			}
		}
		return b.ID, nil
	}
	if err := s.reloadBoards(ctx); err != nil {
		return 0, err
	}
	s.boardsMu.RLock()
	defer s.boardsMu.RUnlock()
	ids := make([]int64, 0, len(s.boards))
	for _, b := range s.boards {
		ids = append(ids, b.ID)
	}
	if len(ids) == 0 {
		return 0, errors.New("no board exists yet, so its kinds are unknown; post to your board and call hera_board_kinds again")
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids[0], nil
}

// OrientationKinds renders the short "Board kinds" section for orientation
// prompts: enabled kinds with their guidance. It returns "" when the board is
// disabled, unavailable, or has no kinds, so callers omit the section
// silently. Nothing is cached: the section is only as fresh as the spawn.
func OrientationKinds(store Store, roleID int64) string {
	if store == nil || IsDisabled(store) {
		return ""
	}
	kinds, err := store.HeraBoardKinds(roleID)
	if err != nil || len(kinds) == 0 {
		return ""
	}
	return RenderKindsSection(kinds)
}

// RenderKindsSection formats kinds for an orientation prompt.
func RenderKindsSection(kinds []Kind) string {
	var b strings.Builder
	b.WriteString("Board kinds (the human manages these in Takk Settings; this list is fixed at spawn, call hera_board_kinds for the live one before choosing a kind):\n")
	for _, k := range kinds {
		fmt.Fprintf(&b, "- %s", k.Key)
		if k.Key == db.HeraBoardKindTask {
			b.WriteString(" (pass kind=\"task\"; Takk stores it as " + TaskKind + ")")
		} else if k.Label != "" && k.Label != k.Key {
			fmt.Fprintf(&b, " (%s)", k.Label)
		}
		if k.Guidance != "" {
			fmt.Fprintf(&b, ": %s", oneLine(k.Guidance))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// managedInSettings reports Takk's refusal to publish a host kind over a kind
// the owner created in Settings > Item types.
func managedInSettings(err error) bool {
	var response *client.Error
	return errors.As(err, &response) && response.Code == "conflict" && strings.Contains(response.Message, "managed in Settings")
}

// ValidCustomKindKey reports whether key looks like a human-created
// namespace/name kind. Takk stays the authority on whether it is enabled.
func ValidCustomKindKey(key string) bool {
	ns, name, ok := strings.Cut(key, "/")
	return ok && key != TaskKind && validKindPart(ns) && validKindPart(name)
}

func validKindPart(p string) bool {
	if p == "" || len(p) > 40 || p[0] < 'a' || p[0] > 'z' {
		return false
	}
	for _, r := range p {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// checkContent accepts built-in kinds and human-created custom kinds.
func checkContent(kind, subject, body string) error {
	if ValidCustomKindKey(kind) {
		return db.CheckBoardText(subject, body)
	}
	return db.CheckBoardContent(kind, subject, body)
}
