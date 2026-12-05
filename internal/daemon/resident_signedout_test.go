package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// A move off a signed-out account must say so, not "hit its usage limit".
func TestResidentMoveNoticeSignedOut(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Resident.Name = "Solo"
	text, subject, body := residentMoveNotice(cfg, agent.ResidentMoveSignedOut, "personal", "default", usagebudget.Reading{}, time.Now(), "Your conversation carried over.")
	testutil.Contains(t, text, "because personal is signed out")
	testutil.Contains(t, subject, "personal to default")
	testutil.Contains(t, body, "Run /login for personal")
}

func TestResidentMoveNoticeDuplicate(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Resident.Name = "Solo"
	text, _, body := residentMoveNotice(cfg, agent.ResidentMoveDuplicate, "personal", "default", usagebudget.Reading{}, time.Now(), "")
	testutil.Contains(t, text, "same Claude login as another account")
	testutil.Contains(t, body, "Run /login for personal with its own account")
	// The identity state can clear between the decision and the notice.
	testutil.Contains(t, body, "same Claude login as another account, so Solo was moved to default")
}

// manualOnFlaggedWork puts the resident on "work" by hand while work is
// flagged signed out, with default healthy, and stubs the one-time re-check.
func manualOnFlaggedWork(t *testing.T, fixed bool) (*switchEnv, *int) {
	t.Helper()
	se := newSwitchEnv(t)
	se.recovered("default")
	se.onWork(db.OverrideByManual, 0)
	usagebudget.ResetHealthForTest()
	t.Cleanup(usagebudget.ResetHealthForTest)
	usagebudget.SetHealthForTest("work", usagebudget.Health{State: usagebudget.HealthSignedOut, Since: time.Now()})
	calls := 0
	se.m.recheck = func(_ context.Context, _ config.Config, account string) {
		calls++
		testutil.Equal(t, account, "work")
		if fixed {
			usagebudget.ResetHealthForTest()
		}
	}
	return se, &calls
}

func waitRecheck(t *testing.T, se *switchEnv) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		se.m.mu.Lock()
		done := se.m.recheckDone != "" && se.m.recheckRunning == ""
		se.m.mu.Unlock()
		if done {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("re-check never finished")
}

// A manual move onto an account the human just fixed is not undone by the
// stale signed-out flag: Argus re-checks it first.
func TestAutoSwitch_ManualMoveRechecksFixedAccount(t *testing.T) {
	se, calls := manualOnFlaggedWork(t, true)
	se.tickN(1)
	waitRecheck(t, se)
	se.tickN(3)
	testutil.False(t, se.moved())
	testutil.Equal(t, *calls, 1)
}

// When the re-check confirms the account is still signed out, the resident
// moves off it as usual, and the re-check is not repeated.
func TestAutoSwitch_ManualMoveStillSignedOutMoves(t *testing.T) {
	se, calls := manualOnFlaggedWork(t, false)
	se.tickN(1)
	testutil.False(t, se.moved())
	waitRecheck(t, se)
	se.tickN(2)
	testutil.True(t, se.moved())
	testutil.Equal(t, *calls, 1)
	row, _ := se.db.Get(se.task.ID)
	testutil.Equal(t, row.Account, "")
}

// A stale re-check finishing after a newer move's one never overwrites it.
func TestFinishRecheckIgnoresStaleKey(t *testing.T) {
	m := &residentManager{}
	m.recheckRunning = "move2|work"
	m.finishRecheck("move1|work")
	testutil.Equal(t, m.recheckRunning, "move2|work")
	testutil.Equal(t, m.recheckDone, "")
	m.finishRecheck("move2|work")
	testutil.Equal(t, m.recheckRunning, "")
	testutil.Equal(t, m.recheckDone, "move2|work")
	m.finishRecheck("move1|work")
	testutil.Equal(t, m.recheckDone, "move2|work")
}
