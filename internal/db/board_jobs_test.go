package db

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestExternalArchiveChecksBeforeTransactionAndQueuesForward(t *testing.T) {
	f := newUnitFixture(t)
	f.d.UseExternalBoard()
	unavailable := errors.New("board unavailable")
	in := ArchiveUnitInput{RoleID: f.sub.ID, BoardSnapshot: func() (ArchiveBoardSnapshot, error) {
		// A callback under the transaction mutex would deadlock on this read.
		_, err := f.d.Get(f.task.ID)
		testutil.NoError(t, err)
		return ArchiveBoardSnapshot{}, unavailable
	}}
	_, err := f.d.ArchiveHeraUnit(in)
	testutil.Contains(t, err.Error(), "board unavailable")
	f.assertUntouched(t)
	in.BoardSnapshot = func() (ArchiveBoardSnapshot, error) {
		return ArchiveBoardSnapshot{Blocks: map[int64]string{f.cc.ID: "open deferred decision"}}, nil
	}
	_, err = f.d.ArchiveHeraUnit(in)
	testutil.Contains(t, err.Error(), "open deferred decision")
	f.assertUntouched(t)
	in.BoardSnapshot = func() (ArchiveBoardSnapshot, error) { return ArchiveBoardSnapshot{Blocks: map[int64]string{}}, nil }
	in.PreCommit = func(string) error { return errors.New("busy again") }
	_, err = f.d.ArchiveHeraUnit(in)
	testutil.Contains(t, err.Error(), "busy again")
	jobs, err := f.d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 0)

	in.PreCommit = nil
	_, err = f.d.ArchiveHeraUnit(in)
	testutil.NoError(t, err)
	jobs, err = f.d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 1)
	testutil.True(t, jobs[0].ID > 0)
	testutil.Equal(t, jobs[0].Op, "move_fyi")
	testutil.Equal(t, jobs[0].RoleID, f.cc.ID)
	testutil.Equal(t, jobs[0].Target, f.pc.ID)
	legacy, err := f.d.ListHeraBoardItems(f.cc.ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(legacy), 2)
	testutil.NoError(t, f.d.CompleteBoardJob(jobs[0].ID))
	jobs, err = f.d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 0)
}

func TestExternalSoloTaskArchiveAndPrunePersistBoardJobs(t *testing.T) {
	d := testDB(t)
	task := &model.Task{Name: "Solo"}
	testutil.NoError(t, d.Add(task))
	item, err := d.PostHeraTaskBoardItem(task.ID, "fyi", "Preserve", "", HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	d.UseExternalBoard()
	testutil.NoError(t, d.SetArchived(task.ID, true))
	legacy, err := d.ListHeraBoardItems(item.RoleID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(legacy), 1)
	pruned, skipped, err := d.PruneTasks([]string{task.ID})
	testutil.NoError(t, err)
	testutil.Equal(t, len(pruned), 1)
	testutil.Equal(t, skipped, 0)
	_, err = d.HeraRole(item.RoleID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	jobs, err := d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 2)
	testutil.Equal(t, jobs[0].Op, "archive")
	testutil.Equal(t, jobs[1].Op, "hide")
	testutil.Equal(t, jobs[1].RoleID, item.RoleID)
}

func TestExternalHandoffQueuesBoardPostWithSettlement(t *testing.T) {
	for _, outcome := range []HandoffOutcome{HandoffMerged, HandoffClosed} {
		t.Run(string(outcome), func(t *testing.T) {
			f := newHandoffFixture(t)
			archiveHandedOff(t, f)
			f.d.UseExternalBoard()
			settled, err := f.d.SettleHandoff(f.task.ID, outcome, "https://example.com/pull/1")
			testutil.NoError(t, err)
			testutil.True(t, settled)
			jobs, err := f.d.PendingBoardJobs()
			testutil.NoError(t, err)
			testutil.Equal(t, len(jobs), 1)
			testutil.Equal(t, jobs[0].Op, "post")
			testutil.Equal(t, jobs[0].RoleID, f.coord.ID)
			task, err := f.d.Get(f.task.ID)
			testutil.NoError(t, err)
			if outcome == HandoffMerged {
				testutil.Equal(t, jobs[0].Kind, "fyi")
				testutil.True(t, task.Archived)
				testutil.Equal(t, task.Status, model.StatusComplete)
			} else {
				testutil.Equal(t, jobs[0].Kind, "decision")
				testutil.False(t, task.Archived)
				testutil.Equal(t, task.Status, model.StatusInProgress)
			}
			items, err := f.d.ListHeraBoardItems(f.coord.ID, true)
			testutil.NoError(t, err)
			testutil.Equal(t, len(items), 0)
			records, err := f.d.ArchiveRecordsForTask(f.task.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, len(records), 1)
			testutil.Equal(t, records[0].Kind, ArchiveKindHandedOff)
			testutil.False(t, records[0].SettledAt.IsZero())
		})
	}
}

func TestExternalApprovalAuthorityWithoutLegacyItem(t *testing.T) {
	d, call, now := approvalFixture(t)
	d.UseExternalBoard()
	network := errors.New("board unavailable")
	_, allow, err := d.RequestResidentApprovalWithBoard(call, now, func(int64, string, string) (*HeraBoardItem, error) {
		return nil, network
	})
	testutil.ErrorIs(t, err, network)
	testutil.False(t, allow)
	var roleID int64
	a, allow, err := d.RequestResidentApprovalWithBoard(call, now, func(role int64, subject, body string) (*HeraBoardItem, error) {
		roleID = role
		testutil.Equal(t, subject, "Approve call: Bash")
		testutil.Contains(t, body, "9007199254740993")
		legacy, err := d.ListHeraBoardItems(role, true)
		testutil.NoError(t, err)
		testutil.Equal(t, len(legacy), 0)
		return &HeraBoardItem{ID: 91, RoleID: role, CreatedAt: now}, nil
	})
	testutil.NoError(t, err)
	testutil.False(t, allow)
	testutil.Equal(t, a.BoardID, int64(91))
	testutil.ErrorIs(t, d.ResidentApprovalResponseError(a.BoardID, now), ErrResidentApproval)
	testutil.NoError(t, d.WithdrawResidentApproval(a.BoardID, "no longer needed", now.Add(time.Second)))
	testutil.ErrorIs(t, d.WithdrawResidentApproval(a.BoardID, "", now), ErrResidentApproval)
	states, err := d.ResidentApprovalBoardStates(roleID)
	testutil.NoError(t, err)
	testutil.Equal(t, states[a.BoardID].State, ApprovalWithdrawn)
	testutil.Equal(t, states[a.BoardID].Resolver, "agent")
	testutil.Contains(t, states[a.BoardID].Note, "no longer needed")
	jobs, err := d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 1)
	testutil.Equal(t, jobs[0].ItemID, a.BoardID)
	legacy, err := d.ListHeraBoardItems(roleID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(legacy), 0)

	next := now.Add(2 * time.Second)
	a, _, err = d.RequestResidentApprovalWithBoard(call, next, func(role int64, _, _ string) (*HeraBoardItem, error) {
		return &HeraBoardItem{ID: 92, RoleID: role, CreatedAt: next}, nil
	})
	testutil.NoError(t, err)
	testutil.NoError(t, d.DecideResidentApproval(a.BoardID, next, call.Launch, true, next))
	consumed, allow, err := d.RequestResidentApprovalWithBoard(call, next.Add(time.Second), nil)
	testutil.NoError(t, err)
	testutil.True(t, allow)
	testutil.Equal(t, consumed.State, ApprovalConsumed)
	jobs, err = d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 3)
}

func TestTransportNoteRoundTrip(t *testing.T) {
	d := testDB(t)
	role := mkRole(t, d, mkOrch(t, d, "Transport notes").ID, "coord", HeraKindCoordinator)
	const marker = "reference"
	const exact = "NUL\x00text"
	testutil.NoError(t, d.SaveBoardNote(role.ID, 101, marker, exact))
	note, err := d.BoardNote(role.ID, 101, marker)
	testutil.NoError(t, err)
	testutil.Equal(t, note, exact)
	note, err = d.BoardNote(role.ID, 102, marker)
	testutil.NoError(t, err)
	testutil.Equal(t, note, marker)
}

func TestBoardJobsRejectCorruptPayloadWithoutAcknowledgingIt(t *testing.T) {
	d := testDB(t)
	_, err := d.conn.Exec(`INSERT INTO board_jobs(id,payload) VALUES(1,'broken-json')`)
	testutil.NoError(t, err)
	_, err = d.PendingBoardJobs()
	testutil.Error(t, err)
	var count int
	testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM board_jobs WHERE id=1`).Scan(&count))
	testutil.Equal(t, count, 1)
	testutil.NoError(t, d.CompleteBoardJob(1))
	jobs, err := d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 0)
}

func TestExternalSoloBoardProvisionFailureRollsBackOwnership(t *testing.T) {
	d := testDB(t)
	task := &model.Task{Name: "Solo"}
	testutil.NoError(t, d.Add(task))
	unavailable := errors.New("board unavailable")
	_, err := d.EnsureHeraTaskBoard(task.ID, func(int64) error { return unavailable })
	testutil.ErrorIs(t, err, unavailable)
	_, err = d.HeraTaskBoard(task.ID)
	testutil.ErrorIs(t, err, ErrHeraNotFound)
	var provisioned int64
	binding, err := d.EnsureHeraTaskBoard(task.ID, func(roleID int64) error {
		provisioned = roleID
		return nil
	})
	testutil.NoError(t, err)
	testutil.Equal(t, binding.RoleID, provisioned)
	reused, err := d.EnsureHeraTaskBoard(task.ID, func(roleID int64) error {
		return fmt.Errorf("unexpected second provision of role %d", roleID)
	})
	testutil.NoError(t, err)
	testutil.Equal(t, reused.ID, binding.ID)
	owners, err := d.ListHeraTaskBoardOwners()
	testutil.NoError(t, err)
	testutil.Equal(t, len(owners), 1)
	testutil.Equal(t, owners[0].RoleID, provisioned)
}
