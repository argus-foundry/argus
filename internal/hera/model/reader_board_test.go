package model_test

import (
	"testing"

	"github.com/argus-foundry/argus/internal/hera/model"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestResidentReaderForwardsOptionalBoard(t *testing.T) {
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	task, _, err := d.EnsureResidentTask(t.TempDir())
	testutil.NoError(t, err)
	o, err := d.EnsureResidentOrchestrator(task.ID)
	testutil.NoError(t, err)
	roles, err := d.ListHeraRoles(o.ID, false)
	testutil.NoError(t, err)
	boards, listener := boardtest.Takk(t, d)
	item, err := boards.PostHeraBoardItem(roles[0].ID, "fyi", "Reminder", "Body")
	testutil.NoError(t, err)
	r := model.NewResidentReader(struct {
		model.HeraReader
		board.Store
	}{d, boards}, d)
	items, err := r.ListHeraBoardItems(roles[0].ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.Equal(t, items[0].ID, item.ID)
	testutil.NoError(t, boards.ResolveHeraBoardItem(roles[0].ID, item.ID, "human", ""))
	items, err = r.ListHeraBoardItems(roles[0].ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 0)
	items, err = r.ListHeraBoardItems(roles[0].ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.True(t, items[0].Resolved)
	// A legacy reader without optional board support still degrades to empty.
	narrow := struct{ model.HeraReader }{d}
	items, err = model.NewResidentReader(narrow, d).ListHeraBoardItems(roles[0].ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 0)
	listener.Close()
	_, err = r.ListHeraBoardItems(roles[0].ID, false)
	testutil.True(t, err != nil)
}
