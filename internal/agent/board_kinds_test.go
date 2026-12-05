package agent

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestOrientationBoardKindsSection(t *testing.T) {
	t.Cleanup(func() { SetBoardKindsProvider(nil) })

	base := HeraCoordinatorOrientation("orch")
	testutil.False(t, containsStr(base, "Board kinds"))

	section := "Board kinds (fixed at spawn):\n- fyi: Info\n"
	SetBoardKindsProvider(func() string { return section })
	for name, got := range map[string]string{
		"coordinator":     HeraCoordinatorOrientation("orch"),
		"worker":          HeraWorkerOrientation("orch", "coord"),
		"sub-coord":       HeraSubCoordinatorOrientation("child", "parent", "coord"),
		"resident-worker": "",
	} {
		if name == "resident-worker" {
			testutil.False(t, containsStr(HeraWorkerOrientation("orch", "coord", true), "Board kinds"))
			continue
		}
		testutil.True(t, containsStr(got, section))
	}

	// A disabled or unavailable board yields no section and no stray separator.
	SetBoardKindsProvider(func() string { return "" })
	testutil.Equal(t, HeraCoordinatorOrientation("orch"), base)
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
