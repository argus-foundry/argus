package daemon

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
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
