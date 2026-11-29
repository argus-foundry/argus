package tui

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRerenderPressConfirmation(t *testing.T) {
	testutil.Equal(t, rerenderForceWindow, 3*time.Second)
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		name, task, pane string
		pid              int
		delay            time.Duration
		want             bool
	}{
		{"same target", "t", "tasks", 1, time.Second, true},
		{"window boundary", "t", "tasks", 1, rerenderForceWindow, true},
		{"expired", "t", "tasks", 1, rerenderForceWindow + time.Nanosecond, false},
		{"different task", "other", "tasks", 1, time.Second, false},
		{"different pane", "t", "hera-coord", 1, time.Second, false},
		{"different process", "t", "tasks", 2, time.Second, false},
		{"clock moved backwards", "t", "tasks", 1, -time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p rerenderPress
			testutil.False(t, p.confirm("t", "tasks", 1, now))
			testutil.Equal(t, p.confirm(tc.task, tc.pane, tc.pid, now.Add(tc.delay)), tc.want)
			if tc.want {
				testutil.False(t, p.confirm(tc.task, tc.pane, tc.pid, now.Add(tc.delay+time.Millisecond)))
			}
		})
	}
}
