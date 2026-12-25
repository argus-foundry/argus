package model

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

type blockerReader struct {
	*db.DB
	items []*db.HeraBoardItem
}

func (r blockerReader) ListHeraBoardItems(int64, bool) ([]*db.HeraBoardItem, error) {
	return r.items, nil
}

// The TUI rail mark reads only what BuildModel counts.
func TestBuildModelCountsBlockers(t *testing.T) {
	d := memDB(t)
	orch := seedOrch(t, d, "blocked")
	seedBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "t-coord")
	m, err := BuildModel(blockerReader{d, []*db.HeraBoardItem{
		{Kind: "action", Blocking: true, Read: true},
		{Kind: "ops/quiet", Blocking: true, KindQuiet: true},
		{Kind: "action"},
	}}, nil, nil, nil, nil)
	testutil.NoError(t, err)
	role := m.OrchByID(orch).CoordRole()
	testutil.Equal(t, role.BoardBlockers, 1)
}
