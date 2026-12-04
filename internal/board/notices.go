package board

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// PendingHeraBoardNotices reads the local outbox independently of Takk so
// already persisted doorbells can still ring during a service outage.
func (s *takkStore) PendingHeraBoardNotices() ([]*db.HeraMessage, error) {
	return s.database.PendingHeraBoardNotices()
}

func (s *takkStore) DrainNotices(ctx context.Context) error {
	// A bounded read lets one notify tick finish even if new feedback arrives.
	inbox, err := s.client.Inbox(ctx, client.InboxQuery{Limit: 100})
	if err != nil {
		return unavailable("read integration inbox", err)
	}
	if len(inbox.Notices) == 0 {
		return nil
	}
	boards, err := s.boardSnapshot(ctx)
	if err != nil {
		return err
	}
	for _, notice := range inbox.Notices {
		b, ok := boards[notice.BoardID]
		if !ok {
			continue
		}
		role, _ := keyRole(b.ExternalKey)
		stored, err := s.database.HasTakkBoardNotice(notice.ID)
		if err != nil {
			return err
		}
		if !stored {
			messages, err := s.renderNotice(ctx, role, b, notice)
			if err != nil {
				return err
			}
			if len(messages) > 0 {
				if err := s.database.InsertTakkBoardNotice(role, notice.ID, notice.At, messages); err != nil {
					return err
				}
			}
		}
		if _, err := s.client.AcknowledgeInbox(ctx, client.AckInboxRequest{NoticeIDs: []int64{notice.ID}}); err != nil {
			return unavailable("acknowledge integration notice", err)
		}
		uxlog.Log("[board] Takk acknowledged notice=%d role=%d replay=%v", notice.ID, role, stored)
	}
	return nil
}

func (s *takkStore) renderNotice(ctx context.Context, roleID int64, b client.Board, notice client.Notice) ([]db.HeraMessage, error) {
	var rows []db.HeraMessage
	var decisions []db.BoardDecisionFeedback
	var comments []*db.HeraBoardFYIActionReceipt
	add := func(body, tldr string) { rows = append(rows, db.HeraMessage{Body: body, Tldr: tldr}) }
	for _, feedback := range notice.Feedback {
		r, err := s.client.GetReceipt(ctx, b.ID, feedback.ActionID, feedback.PrincipalID)
		if err != nil {
			return nil, unavailable("read notice receipt", err)
		}
		i, err := projectItem(roleID, r.Item)
		if err != nil {
			return nil, err
		}
		switch i.Kind {
		case "decision":
			switch r.Action {
			case "dismiss", "drop":
				add(db.RenderBoardDroppedDecision(i, r.Note))
			case "answer", "comment":
				actionID := r.ActionID
				if strings.HasPrefix(actionID, legacyAnswerPrefix) {
					actionID = ""
				}
				decisions = append(decisions, db.BoardDecisionFeedback{
					Item: i, Action: r.Action, ChoiceLabel: db.BoardDecisionChoiceLabel(i, r.Choice, r.Note),
					Note: r.Note, ActionID: actionID, Annotations: annotationsFromTakk(r.Annotations),
				})
			}
		case "fyi":
			if r.Action == "comment" || r.Action == "comment_and_dismiss" {
				comments = append(comments, &db.HeraBoardFYIActionReceipt{
					HeraBoardFYIAction: db.HeraBoardFYIAction{ActionID: r.ActionID, ItemID: i.ID,
						Action: r.Action, Note: r.Note, Annotations: annotationsFromTakk(r.Annotations)},
					Item: i,
				})
			}
		case "action", "todo":
			if r.PrincipalID != humanPrincipal {
				i.ResolvedBy = "agent"
			}
			add(db.RenderBoardWorkNotice(i, r.Action, r.Note))
		}
	}
	if len(decisions)+len(comments) == 0 {
		return rows, nil
	}
	open, err := s.list(ctx, b, roleID, client.ListFilter{})
	if err != nil {
		return nil, err
	}
	openDecisions, openFYIs := summaryIDs(open)
	if len(decisions) > 0 {
		body, tldr, err := db.RenderBoardDecisionSummary(roleID, decisions, openDecisions, openFYIs)
		if err != nil {
			return nil, err
		}
		add(body, tldr)
	}
	if len(comments) > 0 {
		body, tldr, err := db.RenderBoardFYISummary(roleID, comments, openDecisions, openFYIs)
		if err != nil {
			return nil, err
		}
		add(body, tldr)
	}
	return rows, nil
}

func summaryIDs(items []*db.HeraBoardItem) (decisions, fyis []string) {
	slices.SortFunc(items, func(a, b *db.HeraBoardItem) int { return cmp.Compare(a.ID, b.ID) })
	for _, i := range items {
		switch i.Kind {
		case "decision":
			decisions = append(decisions, fmt.Sprintf("#%d", i.ID))
		case "fyi":
			fyis = append(fyis, fmt.Sprintf("#%d", i.ID))
		}
	}
	return decisions, fyis
}
