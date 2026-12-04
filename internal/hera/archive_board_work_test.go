package hera

import (
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestArchiveVerdictRefusesBoardWork(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		for _, kind := range []string{"action", "todo", db.HeraBoardKindTask} {
			t.Run(kind, func(t *testing.T) {
				d := archDB(t)
				boards := boardtest.Open(t, d, backend)
				store := ArchiveWithBoard(d, boards)
				_, sub, cc, _ := subCoord(t, d)
				pending, blocking, trigger := true, false, "after release"
				p := db.HeraBoardMetadataPatch{Trigger: &trigger, TriggerPending: &pending}
				if kind == "action" {
					p.Blocking = &blocking
				}
				if kind == db.HeraBoardKindTask {
					deferred := db.HeraBoardTaskDeferred
					p = db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &deferred}}
				}
				row, err := boards.PostHeraBoardItemWithMetadata(cc.ID, kind, "later", "body", p)
				testutil.NoError(t, err)
				v := ArchivableVerdict(store, gitOK, sub)
				testutil.Equal(t, v.Archivable, false)
				testutil.Contains(t, v.Reason, kind)
				if kind == db.HeraBoardKindTask {
					testutil.NoError(t, boards.ResolveHeraBoardWorkItem(cc.ID, row.ID, "dropped", "Handed over to parent"))
					testutil.Equal(t, ArchivableVerdict(store, gitOK, sub).Archivable, true)
				}
			})
		}
	})
}

type boardArchiveRaceStore struct {
	*db.DB
	beforeArchive func()
}

func (s boardArchiveRaceStore) ArchiveHeraUnit(in db.ArchiveUnitInput) (string, error) {
	s.beforeArchive()
	return s.DB.ArchiveHeraUnit(in)
}

func TestArchiveRefusesTaskPostedAfterPreflight(t *testing.T) {
	d := archDB(t)
	_, sub, cc, _ := subCoord(t, d)
	state := db.HeraBoardTaskDeferred
	var row *db.HeraBoardItem
	store := boardArchiveRaceStore{DB: d, beforeArchive: func() {
		var err error
		row, err = d.PostHeraBoardItemWithMetadata(cc.ID, db.HeraBoardKindTask, "Deferred release", "Details", db.HeraBoardMetadataPatch{
			Task: &db.HeraBoardTaskPatch{State: &state},
		})
		testutil.NoError(t, err)
	}}
	res := ArchiveRoleWith(store, nil, gitOK, sub, ArchiveOptions{})
	testutil.Equal(t, res.Archived, false)
	testutil.Contains(t, res.Reason, "open task")
	testutil.NotNil(t, row)
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(cc.ID, row.ID, "dropped", "Parent owns release #2"))
	testutil.True(t, ArchiveRoleWith(d, nil, gitOK, sub, ArchiveOptions{}).Archived)
}

func TestArchiveUnavailableTakkRefusesUnlessForced(t *testing.T) {
	d := archDB(t)
	_, sub, child, _ := subCoord(t, d)
	boards, listener := boardtest.Takk(t, d)
	_, err := boards.PostHeraBoardItem(child.ID, "fyi", "Forward when restored", "")
	testutil.NoError(t, err)
	listener.Close()
	store := ArchiveWithBoard(d, boards)
	res := ArchiveRoleWith(store, nil, gitOK, sub, ArchiveOptions{})
	testutil.False(t, res.Archived)
	testutil.Contains(t, res.Reason, "board unavailable")
	_, err = boards.ArchiveHeraUnit(db.ArchiveUnitInput{RoleID: sub.ID})
	testutil.Contains(t, err.Error(), "board unavailable")
	live, err := d.HeraLiveBindingByRole(sub.ID)
	testutil.NoError(t, err)
	task, err := d.Get(live.ArgusTaskID)
	testutil.NoError(t, err)
	testutil.False(t, task.Archived)
	res = ArchiveRoleWith(store, nil, gitOK, sub, ArchiveOptions{Force: true, Reason: "Board service offline"})
	testutil.True(t, res.Archived)
	task, err = d.Get(live.ArgusTaskID)
	testutil.NoError(t, err)
	testutil.True(t, task.Archived)
	jobs, err := d.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 1)
	testutil.Equal(t, jobs[0].RoleID, child.ID)
}

func TestArchivePushesFYIThroughSelectedStore(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		d := archDB(t)
		parent, sub, child, _ := subCoord(t, d)
		boards := boardtest.Open(t, d, backend)
		item, err := boards.PostHeraBoardItem(child.ID, "fyi", "Summary", "Details")
		testutil.NoError(t, err)
		res := ArchiveRoleWith(ArchiveWithBoard(d, boards), nil, gitOK, sub, ArchiveOptions{})
		testutil.True(t, res.Archived)
		boardtest.Drain(t, boards)
		up, err := boards.ListHeraBoardItems(parent.ID, false)
		testutil.NoError(t, err)
		testutil.Equal(t, len(up), 1)
		testutil.Contains(t, up[0].Subject, "Summary")
		testutil.Contains(t, up[0].Body, "— moved from "+sub.Name+" fyi #")
		down, err := boards.ListHeraBoardItems(child.ID, true)
		testutil.NoError(t, err)
		testutil.Equal(t, len(down), 1)
		testutil.Equal(t, down[0].ID, item.ID)
		testutil.True(t, down[0].Resolved)
	})
}
