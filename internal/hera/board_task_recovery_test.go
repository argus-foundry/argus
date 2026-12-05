package hera

import (
	"fmt"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRecycleSeedTaskSummary(t *testing.T) {
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	_, _, role := seedRecycleCoordinator(t, d, "recycle-tasks", "/wt/coord", "coord", "mission")
	boards, _ := boardtest.Takk(t, d)
	post := func(subject, state string, blocker *db.HeraBoardTaskBlocker) int64 {
		t.Helper()
		item, err := boards.PostHeraBoardItemWithMetadata(role.ID, db.HeraBoardKindTask, subject, "Private body", db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{
			State: &state, Blocker: db.HeraBoardTaskField[db.HeraBoardTaskBlocker]{Set: blocker != nil, Value: blocker},
		}})
		testutil.NoError(t, err)
		return item.ID
	}
	deferred := post("Later", db.HeraBoardTaskDeferred, nil)
	pending := post("Next", db.HeraBoardTaskPending, nil)
	blocked := post(`Ship "pilot"`, db.HeraBoardTaskBlocked, &db.HeraBoardTaskBlocker{Kind: "external", Detail: `Vendor says "Friday"`})
	for i := range 22 {
		post(fmt.Sprintf("Parked %d", i), db.HeraBoardTaskDeferred, nil)
	}
	closed := post("Settled", db.HeraBoardTaskPending, nil)
	testutil.NoError(t, boards.ResolveHeraBoardWorkItem(role.ID, closed, "done", ""))
	seed, err := BuildRecycleSeedPrompt(d, role.ID, "", boards)
	testutil.NoError(t, err)
	testutil.Contains(t, seed, "## Tasks (25 open, 5 omitted)")
	testutil.Contains(t, seed, fmt.Sprintf(`#%d [blocked] "Ship \"pilot\"" (external) "Vendor says \"Friday\""`, blocked))
	testutil.Contains(t, seed, "hera_board_list(kind=\"task\")")
	index := func(id int64) int { return strings.Index(seed, fmt.Sprintf("- #%d ", id)) }
	testutil.True(t, index(blocked) >= 0 && index(blocked) < index(pending) && index(pending) < index(deferred))
	testutil.Equal(t, strings.Count(seed, "\n- #"), 20)
	testutil.False(t, strings.Contains(seed, "Private body"))
	testutil.False(t, strings.Contains(seed, "Settled"))
}

func TestBoardTasksSummaryReadError(t *testing.T) {
	testutil.Equal(t, BoardTasksSummary(failedBoardReader{}, 1), BoardTasksUnavailable)
	testutil.Contains(t, BoardSummary(failedBoardReader{}, &db.HeraRole{ID: 1, Kind: db.HeraKindCoordinator}), BoardTasksUnavailable)
}
