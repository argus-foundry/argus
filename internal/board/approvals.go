package board

import (
	"context"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

func projectApproval(item *db.HeraBoardItem, state db.ResidentApprovalBoardState) {
	if state.State == "" {
		return
	}
	item.ResidentApproval = true
	item.ApprovalState = state.State
	if state.State != db.ApprovalPending {
		item.Resolved = true
		item.ResolvedBy = state.Resolver
		item.ResolutionNote = state.Note
		item.UpdatedAt = state.UpdatedAt
	}
}

func (s *takkStore) projectOwnedItem(role int64, wire client.Item) (*db.HeraBoardItem, error) {
	item, err := s.projectNote(role, wire)
	if err != nil || item.Kind != "decision" {
		return item, err
	}
	states, err := s.database.ResidentApprovalBoardStates(role)
	if err != nil {
		return nil, err
	}
	projectApproval(item, states[item.ID])
	return item, nil
}

func (s *takkStore) RequestResidentApproval(call db.ApprovalCall, now time.Time) (*db.ResidentApproval, bool, error) {
	// The daemon owns hook requests. Serialize the split request so concurrent
	// calls cannot both post a decision for the same pending grant.
	s.approvalsMu.Lock()
	defer s.approvalsMu.Unlock()
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	var posted *db.HeraBoardItem
	a, allow, err := s.database.RequestResidentApprovalWithBoard(call, now, func(role int64, subject, body string) (*db.HeraBoardItem, error) {
		item, err := s.postApproval(ctx, role, subject, body)
		posted = item
		return item, err
	})
	if posted != nil && (err != nil || a.BoardID != posted.ID) {
		if cleanupErr := s.resolveLifecycleItem(ctx, posted.RoleID, posted.ID, "dismiss", "Approval request could not be recorded"); cleanupErr != nil {
			uxlog.Log("[resident-approval] discard unrecorded item=%d: %v", posted.ID, cleanupErr)
		}
	}
	if err == nil {
		if posted != nil && a.BoardID == posted.ID {
			s.emitChanges(ctx, a.RoleID, boardChange{a.BoardID, "posted"})
		}
		if !allow {
			s.retryLifecycleJobs()
		}
	}
	return a, allow, err
}

func (s *takkStore) postApproval(ctx context.Context, roleID int64, subject, body string) (*db.HeraBoardItem, error) {
	b, err := s.roleBoard(ctx, roleID, true)
	if err != nil {
		return nil, err
	}
	wire, err := s.client.PostItem(ctx, b.ID, client.PostInput{
		Kind: "decision", Subject: subject, Body: body, Assignee: administrator,
	})
	if err != nil {
		return nil, itemError("post resident approval", err)
	}
	return projectItem(roleID, wire)
}

// RecordResidentApprovalDecision is the local human entry point. The
// notification tick owns network retries, including decisions made from a
// separate TUI process.
func RecordResidentApprovalDecision(database *db.DB, cfg config.BoardConfig, id int64, expected time.Time, launch string, approve bool, now time.Time) error {
	if cfg.Backend == "takk" {
		database.UseExternalBoard()
	}
	return database.DecideResidentApproval(id, expected, launch, approve, now)
}

func (s *takkStore) DecideResidentApproval(id int64, expected time.Time, launch string, approve bool, now time.Time) error {
	if err := s.database.DecideResidentApproval(id, expected, launch, approve, now); err != nil {
		return err
	}
	s.retryLifecycleJobs()
	return nil
}

func (s *takkStore) SweepResidentApprovals(launch string, now time.Time) (int, error) {
	n, err := s.database.SweepResidentApprovals(launch, now)
	if err == nil {
		s.retryLifecycleJobs()
	}
	return n, err
}
