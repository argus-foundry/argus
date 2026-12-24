package board

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// PendingHeraBoardNotices reads the local outbox independently of Takk so
// already persisted doorbells can still ring during a service outage.
func (s *takkStore) PendingHeraBoardNotices() ([]*db.HeraMessage, error) {
	return s.database.PendingHeraBoardNotices()
}

const noticeBatchLimit = 100

// WatchNotices keeps external calls off the pane delivery tick.
func WatchNotices(ctx context.Context, store Store, interval time.Duration) {
	drainer, ok := store.(interface{ DrainNotices(context.Context) error })
	if !ok || IsDisabled(store) {
		return // a disabled board has nothing to drain; idle without a ticker
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := drainer.DrainNotices(ctx); err != nil {
				uxlog.Log("[board] notice bridge failed: %v", err)
			}
		}
	}
}

func (s *takkStore) DrainNotices(ctx context.Context) error {
	jobsErr := s.drainLifecycleJobs(ctx)
	noticesErr := s.drainTakkNotices(ctx)
	s.refreshAttention(ctx)
	return errors.Join(jobsErr, noticesErr)
}

func (s *takkStore) drainTakkNotices(ctx context.Context) error {
	ctx, cancel := boardContext(ctx)
	defer cancel()
	inbox, err := s.client.Inbox(ctx, client.InboxQuery{Limit: noticeBatchLimit})
	if err != nil {
		return unavailable("read integration inbox", err)
	}
	if len(inbox.Notices) == 0 {
		s.logForeignNotices(nil)
		return nil
	}
	boards, err := s.boardSnapshot(ctx, true)
	if err != nil {
		return err
	}
	var failures []error
	seen := make(map[int64]bool)
	foreign := make(map[int64]bool)
	for _, notice := range inbox.Notices {
		b, ok := boards[notice.BoardID]
		if !ok {
			foreign[notice.ID] = true
			continue
		}
		seen[notice.ID] = true
		if err := s.drainNotice(ctx, b, notice); err != nil {
			failures = append(failures, err)
		}
	}
	s.logForeignNotices(foreign)
	// The all-board inbox has no cursor. A full page of someone else's
	// feedback can permanently hide Argus notices unless we query our boards.
	if len(inbox.Notices) == noticeBatchLimit && (len(foreign) > 0 || len(failures) > 0) {
		for _, id := range s.inboxBoardOrder(boards) {
			if err := ctx.Err(); err != nil {
				failures = append(failures, unavailable("drain integration inbox", err))
				break
			}
			page, err := s.client.Inbox(ctx, client.InboxQuery{BoardID: id, Limit: noticeBatchLimit})
			s.noticesMu.Lock()
			s.inboxAfterBoard = id
			s.noticesMu.Unlock()
			if err != nil {
				failures = append(failures, unavailable("read board inbox", err))
				continue
			}
			for _, notice := range page.Notices {
				if !seen[notice.ID] {
					if err := s.drainNotice(ctx, boards[id], notice); err != nil {
						failures = append(failures, err)
					}
				}
			}
		}
	}
	return errors.Join(failures...)
}

func (s *takkStore) inboxBoardOrder(boards map[int64]client.Board) []int64 {
	s.noticesMu.Lock()
	after := s.inboxAfterBoard
	s.noticesMu.Unlock()
	ids := make([]int64, 0, len(boards))
	for id := range boards {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	start := sort.Search(len(ids), func(n int) bool { return ids[n] > after })
	return slices.Concat(ids[start:], ids[:start])
}

func (s *takkStore) logForeignNotices(current map[int64]bool) {
	s.noticesMu.Lock()
	defer s.noticesMu.Unlock()
	for id := range current {
		if !s.foreignNotices[id] {
			uxlog.Log("[board] Takk notice belongs to an external board notice=%d", id)
		}
	}
	s.foreignNotices = current
}

func (s *takkStore) drainNotice(ctx context.Context, b client.Board, notice client.Notice) error {
	role, _ := noticeRole(b)
	originalRefs := len(notice.Feedback)
	notice.Feedback = slices.DeleteFunc(notice.Feedback, func(ref client.ReceiptRef) bool {
		return ref.PrincipalID == administrator && strings.HasPrefix(ref.ActionID, archiveResponsePrefix)
	})
	if originalRefs != 0 && len(notice.Feedback) == 0 {
		_, err := s.client.AcknowledgeInbox(ctx, client.AckInboxRequest{NoticeIDs: []int64{notice.ID}})
		if err != nil {
			return unavailable("acknowledge archive notice", err)
		}
		return nil
	}
	stored, err := s.database.HasTakkBoardNotice(notice.ID)
	if err != nil {
		return err
	}
	if !stored {
		messages, err := s.renderNotice(ctx, role, b, notice)
		if err != nil {
			return err
		}
		if err := s.database.InsertTakkBoardNotice(role, notice.ID, notice.At, messages); err != nil {
			return err
		}
		var changes []boardChange
		for _, feedback := range notice.Feedback {
			if feedback.Result != "commented" && s.claimResponseEvent(b.ID, feedback.ActionID) {
				changes = append(changes, boardChange{feedback.ItemID, "notice"})
			}
		}
		s.emitChanges(ctx, role, changes...)
	}
	if _, err := s.client.AcknowledgeInbox(ctx, client.AckInboxRequest{NoticeIDs: []int64{notice.ID}}); err != nil {
		return unavailable("acknowledge integration notice", err)
	}
	uxlog.Log("[board] Takk acknowledged notice=%d role=%d replay=%v", notice.ID, role, stored)
	return nil
}

func fallbackNotice(notice client.Notice) db.HeraMessage {
	tldr := "Aaron responded on the board"
	if len(notice.Feedback) > 0 && notice.Feedback[0].ItemID > 0 {
		tldr = fmt.Sprintf("Aaron responded on board item #%d", notice.Feedback[0].ItemID)
	}
	return db.HeraMessage{Body: tldr + "; see hera_board_list", Tldr: tldr}
}

func (s *takkStore) renderNotice(ctx context.Context, roleID int64, b client.Board, notice client.Notice) ([]db.HeraMessage, error) {
	receipts := make([]client.Receipt, 0, len(notice.Feedback))
	var missing bool
	for _, feedback := range notice.Feedback {
		r, err := s.client.GetReceipt(ctx, b.ID, feedback.ActionID, feedback.PrincipalID)
		if err != nil {
			if apiCode(err, "not_found") {
				missing = true
				continue
			}
			return nil, unavailable("read notice receipt", err)
		}
		receipts = append(receipts, r)
	}
	if !missing {
		messages, err := s.renderReceiptMessages(ctx, roleID, b, receipts)
		switch {
		case errors.Is(err, db.ErrHeraBoardInvalid), errors.Is(err, errInvalidStoredTask):
			uxlog.Log("[board] Takk notice fallback notice=%d role=%d: %v", notice.ID, roleID, err)
		case err != nil:
			return nil, err
		case len(messages) > 0:
			return messages, nil
		default:
			uxlog.Log("[board] Takk notice has unrecognized feedback notice=%d role=%d", notice.ID, roleID)
		}
	} else {
		uxlog.Log("[board] Takk notice missing receipt notice=%d role=%d", notice.ID, roleID)
	}
	fallback := fallbackNotice(notice)
	for _, receipt := range receipts {
		fallback.BoardAttachments = append(fallback.BoardAttachments, replyAttachments(b.ID, receipt)...)
	}
	return []db.HeraMessage{fallback}, nil
}

func replyAttachments(boardID int64, r client.Receipt) []db.BoardReplyAttachment {
	var refs []db.BoardReplyAttachment
	for position, attachment := range r.Attachments {
		refs = append(refs, db.BoardReplyAttachment{
			BoardID: boardID, ItemID: r.Item.ID, PrincipalID: r.PrincipalID, ActionID: r.ActionID,
			AttachmentID: attachment.ID, Position: position, MediaType: attachment.MediaType, Size: attachment.Size,
		})
	}
	return refs
}

func (s *takkStore) renderReceiptMessages(ctx context.Context, roleID int64, b client.Board, receipts []client.Receipt) ([]db.HeraMessage, error) {
	var rows []db.HeraMessage
	var decisions []db.BoardDecisionFeedback
	var comments []*db.HeraBoardFYIActionReceipt
	var decisionImages, fyiImages []db.BoardReplyAttachment
	add := func(body, tldr string) *db.HeraMessage {
		rows = append(rows, db.HeraMessage{Body: body, Tldr: tldr})
		return &rows[len(rows)-1]
	}
	for _, r := range receipts {
		refs := replyAttachments(b.ID, r)
		i, err := s.projectOwnedItem(roleID, r.Item)
		if err != nil {
			return nil, err
		}
		if i.ResidentApproval {
			add(fmt.Sprintf("[argus] Board feedback on deferred call #%d did not grant permission. Use Approve or Deny in Argus to decide the exact call.", i.ID),
				fmt.Sprintf("Deferred call #%d requires an Argus approval decision", i.ID)).BoardAttachments = refs
			continue
		}
		switch i.Kind {
		case "decision":
			switch r.Action {
			case "dismiss", "drop":
				add(db.RenderBoardDroppedDecision(i, i.ResolutionNote)).BoardAttachments = refs
				continue
			case "answer", "comment":
				actionID := r.ActionID
				if strings.HasPrefix(actionID, legacyAnswerPrefix) {
					actionID = ""
				}
				decisions = append(decisions, db.BoardDecisionFeedback{
					Item: i, Action: r.Action, ChoiceLabel: db.BoardDecisionChoiceLabel(i, r.Choice, r.Note),
					Note: r.Note, ActionID: actionID, Annotations: annotationsFromTakk(r.Annotations),
				})
				decisionImages = append(decisionImages, refs...)
				continue
			}
		case "fyi":
			if r.Action == "comment" || r.Action == "comment_and_dismiss" {
				comments = append(comments, &db.HeraBoardFYIActionReceipt{
					HeraBoardFYIAction: db.HeraBoardFYIAction{ActionID: r.ActionID, ItemID: i.ID,
						Action: r.Action, Note: r.Note, Annotations: annotationsFromTakk(r.Annotations)},
					Item: i,
				})
				fyiImages = append(fyiImages, refs...)
				continue
			}
		case "action", "todo":
			if r.PrincipalID != s.humanID {
				i.ResolvedBy = "agent"
			}
			if r.Action == "send_back" {
				add(db.RenderBoardSendBackNotice(i, r.Note, annotationsFromTakk(r.Annotations), len(refs))).BoardAttachments = refs
				continue
			}
			add(db.RenderBoardWorkNotice(i, r.Action, r.Note)).BoardAttachments = refs
			continue
		}
		if len(refs) > 0 {
			add(db.RenderBoardWorkNotice(i, r.Action, r.Note)).BoardAttachments = refs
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
		add(body, tldr).BoardAttachments = decisionImages
	}
	if len(comments) > 0 {
		body, tldr, err := db.RenderBoardFYISummary(roleID, comments, openDecisions, openFYIs)
		if err != nil {
			return nil, err
		}
		add(body, tldr).BoardAttachments = fyiImages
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
