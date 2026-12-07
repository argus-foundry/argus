package agent

import (
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

// An unusable account is the caller's mistake, so REST can answer 400.
func TestSpawnHeraCoordinator_UnsupportedAccountIsErrAccount(t *testing.T) {
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	testutil.NoError(t, d.SetBackend("claude", config.Backend{Command: "claude"}))

	_, err = SpawnHeraCoordinator(d, NewRunner(nil), HeraCoordinatorSpawnInput{
		OrchestratorBaseName: "x", RolePrompt: "x", Project: "p", Account: "work",
	})
	testutil.ErrorIs(t, err, ErrAccount)
}
