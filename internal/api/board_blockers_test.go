package api

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardBlockerCounts(t *testing.T) {
	s, _, c, _, decision := boardRESTFixture(t)
	read := func(path string) map[string]any {
		t.Helper()
		w := doBoard(s, "GET", path, "")
		testutil.Equal(t, w.Code, 200)
		var out map[string]any
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	row := func(rows []any) map[string]any {
		t.Helper()
		for _, r := range rows {
			if m := r.(map[string]any); m["role_id"] == float64(c.ID) {
				return m
			}
		}
		t.Fatal("coordinator row missing")
		return nil
	}
	rosterRole := func() map[string]any {
		t.Helper()
		return row(read("/api/hera")["orchestrators"].([]any)[0].(map[string]any)["roles"].([]any))
	}
	counts := func() (map[string]any, map[string]any) {
		t.Helper()
		out := read("/api/hera/board/decision-counts")
		return out, row(out["roles"].([]any))
	}

	// No blockers: nothing extra is sent.
	_, has := rosterRole()["board_blockers"]
	testutil.Equal(t, has, false)
	total, board := counts()
	_, has = total["blocking"]
	testutil.Equal(t, has, false)
	_, has = board["blocking"]
	testutil.Equal(t, has, false)

	blocking := true
	item, err := s.board.PostHeraBoardItemWithMetadata(c.ID, "action", "Stuck", "", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	testutil.NoError(t, s.board.ReadHeraBoardItem(c.ID, item.ID))
	testutil.NoError(t, s.board.ReadHeraBoardItem(c.ID, decision.ID))

	role := rosterRole()
	testutil.Equal(t, role["board_unread"], any(float64(0)))
	testutil.Equal(t, role["board_blockers"], any(float64(1)))
	total, board = counts()
	testutil.Equal(t, total["blocking"], any(float64(1)))
	testutil.Equal(t, board["blocking"], any(float64(1)))
	// The existing total is unchanged by the new field.
	testutil.Equal(t, total["total"], any(float64(2)))

	items := read(fmt.Sprintf("/api/hera/roles/%d/board", c.ID))["items"].([]any)
	testutil.Equal(t, items[0].(map[string]any)["blocker"], any(true))
	_, has = items[1].(map[string]any)["blocker"]
	testutil.Equal(t, has, false)
}
