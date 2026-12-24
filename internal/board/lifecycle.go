package board

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

func (s *takkStore) ArchiveBoardSnapshot() (db.ArchiveBoardSnapshot, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	boards, err := s.boardSnapshot(ctx, false)
	if err != nil {
		return db.ArchiveBoardSnapshot{}, err
	}
	snapshot, err := s.client.BoardCounts(ctx, nil)
	if err != nil {
		return db.ArchiveBoardSnapshot{}, unavailable("check archive boards", err)
	}
	boardsForArchive := db.ArchiveBoardSnapshot{Blocks: make(map[int64]string), FYIs: make(map[int64]int)}
	for _, count := range snapshot.Boards {
		b, known := boards[count.BoardID]
		if !known {
			continue
		}
		role, _ := RoleForExternalKey(b.ExternalKey)
		fyis := count.ByKind["fyi"]
		boardsForArchive.FYIs[role] = fyis.Open + fyis.Deferred + fyis.Returned
		for _, kind := range []string{"decision", "action", "todo", takkTaskKind} {
			if c := count.ByKind[kind]; c.Open+c.Deferred+c.Returned > 0 {
				boardsForArchive.Blocks[role] = "open " + strings.TrimPrefix(kind, "argus/") + " board item"
				break
			}
		}
	}
	return boardsForArchive, nil
}

func (s *takkStore) ArchiveHeraUnit(in db.ArchiveUnitInput) (string, error) {
	in.BoardSnapshot = s.ArchiveBoardSnapshot
	task, err := s.database.ArchiveHeraUnit(in)
	if err == nil {
		s.retryLifecycleJobs()
	}
	return task, err
}

func (s *takkStore) SettleHandoff(taskID string, outcome db.HandoffOutcome, prURL string) (bool, error) {
	settled, err := s.database.SettleHandoff(taskID, outcome, prURL)
	if settled && err == nil {
		s.retryLifecycleJobs()
	}
	return settled, err
}

func (s *takkStore) retryLifecycleJobs() {
	if err := s.drainLifecycleJobs(context.Background()); err != nil {
		uxlog.Log("[board] lifecycle jobs pending: %v", err)
	}
}

var errPermanentBoardJob = errors.New("permanent board job failure")

func (s *takkStore) drainLifecycleJobs(ctx context.Context) error {
	if !s.jobsMu.TryLock() {
		return nil
	}
	defer s.jobsMu.Unlock()
	ctx, cancel := boardContext(ctx)
	defer cancel()
	jobs, err := s.database.PendingBoardJobs()
	if err != nil {
		return err
	}
	var failures []error
	for _, job := range jobs {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		err := s.applyBoardJob(ctx, job)
		if err == nil {
			err = s.database.CompleteBoardJob(job.ID)
		}
		if err == nil {
			continue
		}
		var parked string
		if errors.Is(err, errPermanentBoardJob) || errors.Is(err, db.ErrHeraBoardInvalid) || errors.Is(err, db.ErrHeraBoardNotFound) {
			parked = err.Error()
		}
		if retryErr := s.database.RetryBoardJob(job.ID, parked); retryErr != nil {
			err = errors.Join(err, retryErr)
		} else if parked != "" {
			uxlog.Log("[board] lifecycle job parked id=%d role=%d: %v", job.ID, job.RoleID, err)
			continue
		}
		failures = append(failures, fmt.Errorf("board job %d: %w", job.ID, err))
	}
	return errors.Join(failures...)
}

func (s *takkStore) applyBoardJob(ctx context.Context, job db.BoardJob) error {
	switch job.Op {
	case "approval":
		states, err := s.database.ResidentApprovalBoardStates(job.RoleID)
		if err != nil {
			return err
		}
		state, ok := states[job.ItemID]
		if !ok {
			return nil
		}
		wire, err := s.item(ctx, job.RoleID, job.ItemID)
		if err != nil {
			return err
		}
		if wire.Terminal {
			s.emitChanges(ctx, job.RoleID, boardChange{job.ItemID, "updated"})
			return nil
		}
		return s.resolveLifecycleItem(ctx, job.RoleID, job.ItemID, "dismiss", state.Note)
	case "hide":
		unlock, err := s.lockMapping(ctx)
		if err != nil {
			return err
		}
		defer unlock()
		if err := s.loadBoardsLocked(ctx); err != nil {
			return err
		}
		b := s.cachedBoard(job.RoleID)
		if b.ID == 0 {
			return nil
		}
		return s.syncBoardMetadata(ctx, job.RoleID, b, 0, b.SortOrder, b.Title, true)
	case "post":
		return s.postLifecycleItem(ctx, job.RoleID, job.Kind, job.Subject, job.Body, "")
	case "archive":
		items, err := s.listRoleInContext(ctx, job.RoleID, false)
		if err != nil {
			return err
		}
		for _, item := range items {
			if err := s.archiveItem(ctx, item); err != nil {
				return err
			}
		}
		return nil
	case "move_fyi":
		items, err := s.listRoleInContext(ctx, job.RoleID, false)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.Kind != "fyi" {
				continue
			}
			if job.Target == 0 {
				return fmt.Errorf("%w: no parent coordinator to receive fyi item", errPermanentBoardJob)
			}
			marker := fmt.Sprintf("— moved from %s fyi #%d", job.Subject, item.ID)
			subject := db.TruncateUTF8("["+job.Subject+"] "+item.Subject, 240)
			body := db.TruncateUTF8(item.Body, 64*1024-len(marker)-2) + "\n\n" + marker
			if err := s.postLifecycleItem(ctx, job.Target, "fyi", subject, body, marker); err != nil {
				return err
			}
			if err := s.resolveLifecycleItem(ctx, item.RoleID, item.ID, "dismiss", "pushed to parent coordinator on archive"); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: unknown board job %q", errPermanentBoardJob, job.Op)
	}
}

func (s *takkStore) postLifecycleItem(ctx context.Context, role int64, kind, subject, body, suffix string) error {
	items, err := s.listRoleInContext(ctx, role, true)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Kind == kind && (suffix != "" && strings.HasSuffix(item.Body, suffix) ||
			suffix == "" && item.Subject == subject && item.Body == body) {
			return nil
		}
	}
	_, err = s.postWithMetadata(ctx, role, kind, subject, body, db.HeraBoardMetadataPatch{}, nil)
	return err
}

const archiveResponsePrefix = "argus-task-archive-"

func (s *takkStore) archiveItem(ctx context.Context, item *db.HeraBoardItem) error {
	action := "dismiss"
	switch item.Kind {
	case "action":
		action = "done"
		if item.SentBack != nil {
			action = "dismiss"
		}
	case "todo", db.HeraBoardKindTask:
		action = "dropped"
	}
	return s.resolveLifecycleItem(ctx, item.RoleID, item.ID, action, "Task archived")
}

func (s *takkStore) resolveLifecycleItem(ctx context.Context, role, id int64, action, note string) error {
	wire, err := s.item(ctx, role, id)
	if err != nil {
		return err
	}
	if wire.Terminal {
		return nil
	}
	// A send back can land after the caller chose its action.
	if action == "done" && wire.State == "returned" {
		action = "dismiss"
	}
	r := client.Response{ActionID: rand.Text(), ItemID: id, ExpectedRevision: wire.Revision, Action: action, Note: note}
	if note == "Task archived" {
		r.ActionID = archiveResponsePrefix + r.ActionID
	}
	result, err := s.client.Respond(ctx, wire.BoardID, []client.Response{r})
	if err != nil {
		return itemError("resolve lifecycle item", err)
	}
	if len(result.Results) != 1 || result.Results[0].Receipt == nil {
		return db.ErrHeraBoardConflict
	}
	if s.claimResponseEvent(wire.BoardID, r.ActionID) {
		s.emitChanges(ctx, role, boardChange{id, "resolved"})
	}
	return nil
}
