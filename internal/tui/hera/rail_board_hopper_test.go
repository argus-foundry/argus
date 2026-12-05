package hera

import (
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

// Exercise DB -> model -> rail -> page, so an item admitted by the envelope
// cannot disappear from the hopper through a stale model projection.
func TestBoardHopperFromStoredItems(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		nested bool
	}{
		{kind: "action"}, {kind: "decision"}, {kind: "fyi"},
		{kind: "action", nested: true}, {kind: "decision", nested: true}, {kind: "fyi", nested: true},
	} {
		name := tc.kind
		if tc.nested {
			name += "/folded nested coordinator"
		}
		t.Run(name, func(t *testing.T) {
			d := memDB(t)
			oid := seedOrch(t, d, "attention")
			coord := seedBoundRole(t, d, oid, "coord", db.HeraKindCoordinator, "tc")
			seedBoundRole(t, d, oid, "worker", db.HeraKindWorker, "tw")
			var parentID int64
			if tc.nested {
				parentID = seedOrch(t, d, "parent")
				seedBoundRole(t, d, parentID, "coord", db.HeraKindCoordinator, "tp")
				bridge := seedBoundRole(t, d, parentID, "bridge", db.HeraKindWorker, "")
				_, err := d.CreateHeraBinding(db.CreateHeraBindingInput{RoleID: bridge.ID, ArgusTaskID: "tc", WorktreePath: "/wt/tc"})
				testutil.NoError(t, err)
				testutil.NoError(t, d.CreateHeraOrchLink(parentID, oid, bridge.ID))
			}
			blocking := true
			patch := db.HeraBoardMetadataPatch{}
			if tc.kind == "action" {
				patch.Blocking = &blocking
			}
			store, _ := boardtest.Takk(t, d)
			item, err := store.PostHeraBoardItemWithMetadata(coord.ID, tc.kind, "Needs Aaron", "Details", patch)
			testutil.NoError(t, err)
			p := NewHeraPage(d)
			p.boardStore = store
			p.SetSessionResolver(resolverFor(map[string]*fakeSession{
				"tc": {id: "tc", alive: true}, "tw": {id: "tw", alive: true},
			}))
			p.SetNeedsInput([]string{"tw"})
			p.Refresh()
			r := p.Rail()
			if tc.nested {
				r.collapsed[parentID] = true
				r.SetModel(r.Model())
			}
			testutil.Equal(t, r.coordMarker(oid), rune(0xf01ee))
			testutil.Equal(t, r.NeedsInputCount(), 2)
			testutil.True(t, r.SelectByTaskID("tw"))
			testutil.True(t, p.JumpToNextNeedsInput())
			testutil.Equal(t, p.SelectionContext().FocusTaskID(), "tc")
			testutil.Equal(t, p.detailsOrch().ID, oid)
			if tc.nested {
				testutil.False(t, r.OrchCollapsed(parentID))
				testutil.Equal(t, r.Selection().BridgeChildOrchID, oid)
			}
			testutil.True(t, p.showBoard)
			testutil.Equal(t, p.board.selected().ID, item.ID)
			testutil.False(t, p.board.selected().Read)
			testutil.True(t, p.JumpToNextNeedsInput())
			testutil.Equal(t, p.SelectionContext().FocusTaskID(), "tw")
			// Acknowledging the item removes its envelope and candidate while
			// the worker continues to qualify.
			testutil.NoError(t, store.ReadHeraBoardItem(coord.ID, item.ID))
			p.Refresh()
			testutil.Equal(t, r.coordMarker(oid), heraIconCoord)
			testutil.Equal(t, r.NeedsInputCount(), 1)
			id, ok := r.NextNeedsInputTaskID()
			testutil.True(t, ok)
			testutil.Equal(t, id, "tw")
		})
	}
}

func TestBoardHopperDisabledStillReachesBlockedCoordinator(t *testing.T) {
	d := memDB(t)
	oid := seedOrch(t, d, "blocked")
	coord := seedBoundRole(t, d, oid, "coord", db.HeraKindCoordinator, "tc")
	testutil.NoError(t, d.UpsertHeraRoleStatus(coord.ID, db.HeraStatusBlocked))
	p := NewHeraPage(d)
	p.SetBoardAuto(false)
	p.SetSessionResolver(resolverFor(map[string]*fakeSession{"tc": {id: "tc", alive: true}}))
	p.Refresh()
	testutil.Equal(t, p.Rail().NeedsInputCount(), 1)
	testutil.True(t, p.JumpToNextNeedsInput())
	testutil.Equal(t, p.SelectionContext().FocusTaskID(), "tc")
	testutil.Equal(t, p.SelectionContext().Orch.ID, oid)
	testutil.Equal(t, p.Machine().State(), FocusCoord)
}
