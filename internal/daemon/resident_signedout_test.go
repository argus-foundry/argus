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
