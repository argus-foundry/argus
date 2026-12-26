package hera

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/gdamore/tcell/v2"
)

func TestBoardSendBack(t *testing.T) {
	open := &db.HeraBoardItem{ID: 1, Kind: "action", Subject: "Deploy"}
	returned := &db.HeraBoardItem{ID: 2, Kind: "action", Subject: "Grant", Blocking: true,
		SentBack: &db.HeraBoardSentBack{Note: "I have no access"}}
	press := func(p *HeraPage, r rune) {
		p.handleBoardKey(tcell.NewEventKey(tcell.KeyRune, r, 0), nil)
	}
	page := func(item *db.HeraBoardItem) (*HeraPage, *int, *int) {
		p := NewHeraPage(nil)
		p.board.tab = 2
		p.board.allItems = []*db.HeraBoardItem{item}
		p.board.filter(0)
		var sent, deferred int
		p.OnBoardSendBack = func(*db.HeraBoardItem) { sent++ }
		p.OnBoardDefer = func(*db.HeraBoardItem, bool) { deferred++ }
		return p, &sent, &deferred
	}

	t.Run("open action", func(t *testing.T) {
		p, sent, _ := page(open)
		press(p, 'S')
		testutil.Equal(t, *sent, 1)
		hints := strings.Join(p.board.footerHints(keymap.DefaultKeymap(), true), " ")
		testutil.Contains(t, hints, "S send back")
		testutil.Contains(t, hints, "d defer")
	})

	t.Run("sent back", func(t *testing.T) {
		p, sent, deferred := page(returned)
		press(p, 'S')
		press(p, 'd')
		testutil.Equal(t, *sent, 0)
		testutil.Equal(t, *deferred, 0)
		hints := strings.Join(p.board.footerHints(keymap.DefaultKeymap(), true), " ")
		testutil.Equal(t, strings.Contains(hints, "send back"), false)
		testutil.Equal(t, strings.Contains(hints, "d defer"), false)
		var text []string
		for _, line := range p.board.cardLines(returned, 60) {
			text = append(text, line.text)
		}
		card := strings.Join(text, "\n")
		testutil.Contains(t, card, "Sent back")
		testutil.Contains(t, card, "Not done: I have no access")
		testutil.Equal(t, p.board.openAttentionCount(), 0)
	})

	t.Run("open todo", func(t *testing.T) {
		p, sent, _ := page(&db.HeraBoardItem{ID: 3, Kind: "todo", Subject: "Story"})
		p.board.tab = 3
		p.board.filter(0)
		press(p, 'S')
		testutil.Equal(t, *sent, 1)
		testutil.Contains(t, strings.Join(p.board.footerHints(keymap.DefaultKeymap(), true), " "), "S send back")
	})

	t.Run("sent back todo can still be started", func(t *testing.T) {
		todo := &db.HeraBoardItem{ID: 4, Kind: "todo", Subject: "Story", SentBack: &db.HeraBoardSentBack{Note: "no"}}
		p, sent, _ := page(todo)
		p.board.tab = 3
		p.board.filter(0)
		press(p, 'S')
		testutil.Equal(t, *sent, 0)
		testutil.Contains(t, strings.Join(p.board.footerHints(keymap.DefaultKeymap(), true), " "), "Start it")
	})

	t.Run("other kinds", func(t *testing.T) {
		now := time.Now()
		testutil.Equal(t, canSendBack(&db.HeraBoardItem{Kind: "todo"}), true)
		testutil.Equal(t, canSendBack(&db.HeraBoardItem{Kind: "todo", StartedAt: &now}), false)
		testutil.Equal(t, canSendBack(&db.HeraBoardItem{Kind: "todo", SentBack: &db.HeraBoardSentBack{}}), false)
		testutil.Equal(t, canSendBack(&db.HeraBoardItem{Kind: "fyi"}), false)
		testutil.Equal(t, canSendBack(&db.HeraBoardItem{Kind: "action", Resolved: true}), false)
		testutil.Equal(t, canSendBack(&db.HeraBoardItem{Kind: "action", ResidentApproval: true}), false)
	})
}

func TestBoardSendBackTabCounts(t *testing.T) {
	p := NewHeraPage(nil)
	p.board.allItems = []*db.HeraBoardItem{{ID: 1, Kind: "action", SentBack: &db.HeraBoardSentBack{Note: "no"}}}
	testutil.Equal(t, p.board.counts(), [5]int{})
	tab, ok := p.board.firstOpenTab()
	testutil.True(t, ok)
	testutil.Equal(t, boardTabKinds[tab], "action")
}
