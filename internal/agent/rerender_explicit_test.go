package agent

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestShouldKickExplicitRerender(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		hasSession                             bool
		cols                                   int
		idle, pending, prompt, draft, override bool
		want                                   RerenderDecision
	}{
		{"same width is eligible", true, 100, true, false, false, false, false, RerenderKick},
		{"busy queues", true, 100, false, false, false, false, false, RerenderDeferBusy},
		{"prompt queues", true, 100, true, false, true, false, false, RerenderDeferPrompt},
		{"draft queues", true, 100, true, false, false, true, false, RerenderDeferDraft},
		{"confirmed bypasses every soft gate", true, 100, false, false, true, true, true, RerenderKick},
		{"confirmed still needs a session", false, 100, false, false, true, true, true, RerenderSkip},
		{"confirmed still needs a pane width", true, 0, false, false, true, true, true, RerenderSkip},
		{"confirmed never duplicates pending restart", true, 100, false, true, true, true, true, RerenderSkip},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, ShouldKickExplicitRerender(tc.hasSession, tc.cols, tc.idle, tc.pending, tc.prompt, tc.draft, tc.override), tc.want)
		})
	}
}
