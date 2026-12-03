package hera

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestArchiveVerdictRefusesBoardWork(t *testing.T) {
	for _, kind := range []string{"action", "todo", db.HeraBoardKindTask} {
		t.Run(kind, func(t *testing.T) {
			d := archDB(t)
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
			row, err := d.PostHeraBoardItemWithMetadata(cc.ID, kind, "later", "body", p)
			testutil.NoError(t, err)
			v := ArchivableVerdict(d, gitOK, sub)
			testutil.Equal(t, v.Archivable, false)
			testutil.Contains(t, v.Reason, kind)
			if kind == db.HeraBoardKindTask {
				testutil.NoError(t, d.ResolveHeraBoardWorkItem(cc.ID, row.ID, "dropped", "Handed over to parent"))
				testutil.Equal(t, ArchivableVerdict(d, gitOK, sub).Archivable, true)
			}
		})
	}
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
