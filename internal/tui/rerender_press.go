package tui

import "time"

// rerenderForceWindow bounds deliberate confirmation of a work-loss override.
const rerenderForceWindow = 3 * time.Second

type forcedRerender struct {
	at  time.Time
	pid int
}

type rerenderPress struct {
	taskID, pane string
	pid          int
	at           time.Time
}

// confirm is called only by explicit invocations, never by queued retries.
func (p *rerenderPress) confirm(taskID, pane string, pid int, now time.Time) bool {
	if p.taskID == taskID && p.pane == pane && p.pid == pid && !p.at.IsZero() && !now.Before(p.at) && now.Sub(p.at) <= rerenderForceWindow {
		*p = rerenderPress{}
		return true
	}
	*p = rerenderPress{taskID: taskID, pane: pane, pid: pid, at: now}
	return false
}
