package migrate

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestHistoricalOutcome(t *testing.T) {
	for _, tc := range []struct {
		kind, by, choice, action, want string
	}{
		{"decision", "human", "other", "", "answer"},
		{"decision", "human", "", "", "dismiss"},
		{"decision", "agent", "", "", "dismiss"},
		{"decision", "task_archive", "dropped", "", "dismiss"},
		{"decision", "argus", "", "", "dismiss"},
		{"fyi", "agent", "", "", "dismiss"},
		{"fyi", "human", "", "dismiss", "dismiss"},
		{"fyi", "human", "", "comment_and_dismiss", "comment_and_dismiss"},
		{"fyi", "task_archive", "dismissed", "", "dismiss"},
		{"action", "human", "done", "", "done"},
		{"action", "agent", "done", "", "done"},
		{"action", "task_archive", "dropped", "", ""},
		{"todo", "agent", "done", "", "done"},
		{"todo", "human", "dropped", "", "dropped"},
		{"task", "agent", "done", "", "done"},
		{"task", "agent", "dropped", "", "dropped"},
	} {
		t.Run(tc.kind+"/"+tc.by+"/"+tc.choice+"/"+tc.action, func(t *testing.T) {
			t.Parallel()
			i := db.HeraBoardItem{Kind: tc.kind, Resolved: true, ResolvedBy: tc.by, ResolutionChoice: tc.choice}
			got, err := historicalOutcome(i, tc.action)
			testutil.NoError(t, err)
			testutil.Equal(t, got, tc.want)
		})
	}
}
