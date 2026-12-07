package hera

import (
	"fmt"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
)

func TestTaskBoardItemKeys(t *testing.T) {
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	for _, tc := range []struct {
		name string
		item db.HeraBoardItem
		key  *tcell.EventKey
		want string
	}{
		{"dismiss fyi", db.HeraBoardItem{Kind: "fyi"}, key('x'), "dismiss"},
		{"dismiss decision", db.HeraBoardItem{Kind: "decision"}, key('x'), "dismiss"},
		{"done action", db.HeraBoardItem{Kind: "action"}, key('x'), "done"},
		{"done todo", db.HeraBoardItem{Kind: "todo"}, key('x'), "done"},
		{"start todo", db.HeraBoardItem{Kind: "todo"}, key('s'), "start"},
		{"start fyi", db.HeraBoardItem{Kind: "fyi"}, key('s'), "info"},
		{"defer", db.HeraBoardItem{Kind: "fyi"}, key('d'), "defer true"},
		{"reply", db.HeraBoardItem{Kind: "fyi"}, key('r'), "reply"},
		{"read on expand", db.HeraBoardItem{Kind: "fyi"}, enter, "read"},
		{"copy step", db.HeraBoardItem{Kind: "action", Command: "make"}, key('c'), "copy"},
		{"copy nothing", db.HeraBoardItem{Kind: "fyi"}, key('c'), "info"},
		{"approval without a handler", db.HeraBoardItem{Kind: "action", ResidentApproval: true}, key('x'), "read,info"},
		{"task row is read only", db.HeraBoardItem{Kind: db.HeraBoardKindTask, Task: &db.HeraBoardTask{}}, key('x'), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ""
			record := func(s string) {
				if got != "" {
					got += ","
				}
				got += s
			}
			b := NewTaskBoard()
			b.OnRead = func(int64, int64, time.Time) { record("read") }
			b.OnDismiss = func(int64, int64) { record("dismiss") }
			b.OnDefer = func(_ *db.HeraBoardItem, on bool) { record(fmt.Sprint("defer ", on)) }
			b.OnComplete = func(_ *db.HeraBoardItem, outcome string) { record(outcome) }
			b.OnCopy = func(*db.HeraBoardItem) { record("copy") }
			b.OnReply = func(*db.HeraBoardItem) { record("reply") }
			b.OnInfo = func(string) { record("info") }
			item := tc.item
			item.ID = 1
			b.SetItems([]*db.HeraBoardItem{&item})
			b.HandleKey(tc.key)
			testutil.Equal(t, got, tc.want)
		})
	}
}

func TestTaskBoardMovesWithBoundKeys(t *testing.T) {
	b := NewTaskBoard()
	b.SetItems([]*db.HeraBoardItem{{ID: 1, Kind: "fyi"}, {ID: 2, Kind: "fyi"}})
	b.HandleKey(key('j'))
	testutil.Equal(t, b.Selected().ID, int64(2))
	b.HandleKey(key('k'))
	testutil.Equal(t, b.Selected().ID, int64(1))
}
