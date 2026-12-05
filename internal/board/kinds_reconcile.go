package board

import (
	"context"
	"slices"

	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// kindsResetMarker records that the one-time follow-the-default-list
// reconciliation finished for every Argus board.
const kindsResetMarker = "board.kinds_follow_default_reset"

// legacyKindList is the list Argus itself wrote to every board before Takk
// v0.11.0 (Takk's default list plus the task kind). A board whose list is
// exactly this was never pinned by the human.
var legacyKindList = []string{"decision", "fyi", "action", "todo", TaskKind}

// KindsReconcileResult counts what one reconciliation pass did.
type KindsReconcileResult struct {
	Reset, Following, Pinned, Failed int
	Skipped                          bool
}

func sameKindSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// ReconcileKindLists resets, once, every Argus-created board whose explicit
// kind list equals the one Argus used to write, so it follows the default list
// and offers kinds the human adds in Takk Settings. Boards with any other list
// were pinned on purpose and are left alone. It is idempotent: a board already
// following the default is skipped, so a pass that failed part way is safe to
// rerun, and completion is recorded only when no board failed. A disabled or
// unavailable board is skipped without recording anything.
func ReconcileKindLists(ctx context.Context, store Store) (KindsReconcileResult, error) {
	s, ok := store.(*takkStore)
	if !ok || s.disabled {
		return KindsReconcileResult{Skipped: true}, nil
	}
	if done, err := s.database.GetConfigValue(kindsResetMarker); err == nil && done != "" {
		return KindsReconcileResult{Skipped: true}, nil
	}
	var res KindsReconcileResult
	for after := int64(0); ; {
		reqCtx, cancel := boardContext(ctx)
		page, err := s.client.ListBoards(reqCtx, client.BoardListQuery{AfterID: after})
		cancel()
		if err != nil {
			return res, unavailable("list boards for kind reconciliation", err)
		}
		for _, b := range page.Boards {
			if _, ours := RoleForExternalKey(b.ExternalKey); !ours {
				continue
			}
			s.reconcileBoardKinds(ctx, b, &res)
		}
		if page.NextID == 0 {
			break
		}
		after = page.NextID
	}
	uxlog.Log("[board] kind lists: reset=%d already_following=%d pinned_left_alone=%d failed=%d", res.Reset, res.Following, res.Pinned, res.Failed)
	if res.Failed == 0 {
		if err := s.database.SetConfigValue(kindsResetMarker, "done"); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *takkStore) reconcileBoardKinds(ctx context.Context, b client.Board, res *KindsReconcileResult) {
	reqCtx, cancel := boardContext(ctx)
	defer cancel()
	settings, err := s.client.GetBoardSettings(reqCtx, b.ID)
	if err != nil {
		uxlog.Log("[board] kind list read failed board=%d: %v", b.ID, err)
		res.Failed++
		return
	}
	switch {
	case settings.FollowsDefault:
		res.Following++
	case !sameKindSet(settings.Kinds, legacyKindList):
		res.Pinned++
	default:
		reset, err := s.client.ResetBoardKinds(reqCtx, b.ID)
		if err != nil {
			uxlog.Log("[board] kind list reset failed board=%d: %v", b.ID, err)
			res.Failed++
			return
		}
		if !slices.Contains(reset.Kinds, TaskKind) {
			// The default list lacks the task kind (an external Takk, or a saved
			// kinds setting): put the old list back so Tasks keeps working.
			if _, err := s.client.SetBoardSettings(reqCtx, b.ID, client.BoardSettings{Kinds: settings.Kinds}); err != nil {
				uxlog.Log("[board] kind list restore failed board=%d: %v", b.ID, err)
				res.Failed++
				return
			}
			uxlog.Log("[board] kind list left pinned board=%d: the default list lacks %s", b.ID, TaskKind)
			res.Pinned++
			return
		}
		res.Reset++
	}
}
