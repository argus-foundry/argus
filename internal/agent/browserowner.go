package agent

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/browserproc"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// This minimal envelope deliberately does not depend on launch configuration:
// an existing session keeps its generation through daemon reloads and config
// changes. The process owner is the only lifecycle authority.
type sessionBrowserPolicy struct {
	Version      int    `json:"version"`
	TaskID       string `json:"taskId"`
	Generation   string `json:"generation"`
	OwnershipDir string `json:"ownershipDir"`
	Worktree     string `json:"worktree"`
}

type sessionBrowserOwner struct {
	policy        sessionBrowserPolicy
	valid         bool
	worktree      string
	snapshotOnce  sync.Once
	managedOnce   sync.Once
	unmanagedOnce sync.Once
	managed       []browserproc.Process
	unmanaged     []browserproc.Process
	preserve      atomic.Bool
}

var captureManagedBrowsers = browserproc.CaptureManaged
var browserCloseGrace = func() { time.Sleep(time.Second) }

func readSessionBrowserPolicy(path string) (sessionBrowserPolicy, error) {
	var p sessionBrowserPolicy
	if !filepath.IsAbs(path) {
		return p, errors.New("policy path is not absolute")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return p, errors.New("invalid browser policy file")
	}
	f, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return p, errors.New("browser policy changed")
	}
	b, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(b) > 16384 || json.Unmarshal(b, &p) != nil || p.Version != 1 || p.TaskID == "" || p.Generation == "" || p.OwnershipDir != filepath.Join(filepath.Dir(path), "owners") {
		return sessionBrowserPolicy{}, errors.New("invalid browser policy")
	}
	return p, nil
}

func newSessionBrowserOwner(taskID string, cmd *exec.Cmd) *sessionBrowserOwner {
	var path string
	present := false
	for _, entry := range cmd.Env {
		if value, ok := strings.CutPrefix(entry, "ARGUS_BROWSER_POLICY_FILE="); ok {
			path, present = value, true // effective last override, never inherited ambient config.
		}
	}
	if !present {
		return nil
	}
	owner := &sessionBrowserOwner{worktree: cmd.Dir}
	p, err := readSessionBrowserPolicy(path)
	if err != nil || p.TaskID != taskID {
		uxlog.Log("[browsercleanup] policy rejected task=%s reason=invalid_policy", taskID)
		return owner
	}
	owner.policy, owner.valid = p, true
	return owner
}

func requestBrowserClose(owners string) bool {
	info, err := os.Lstat(owners)
	if err != nil || !info.IsDir() {
		return false
	}
	// Exclusive creation does not follow a pre-existing symlink. The marker is
	// generation-local and carries no process IDs or data from the browser.
	f, err := os.OpenFile(filepath.Join(owners, "close-request"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return true
	}
	if err != nil {
		return false
	}
	return f.Close() == nil
}

func (owner *sessionBrowserOwner) close(reason string) {
	owner.closeScope(reason, false)
}

// snapshot runs before the terminating session can release its runner slot.
// Retaining the raw subset lets a later full stop close an old escaped browser
// without discovering children created by a replacement generation.
func (owner *sessionBrowserOwner) snapshot() {
	if !owner.valid {
		return
	}
	owner.snapshotOnce.Do(func() {
		p := owner.policy
		owner.managed = captureManagedBrowsers(owner.worktree, filepath.Join(db.DataDir(), "worktrees"), p.TaskID, p.Generation, p.OwnershipDir)
		managed := make(map[int]struct{}, len(owner.managed))
		for _, process := range owner.managed {
			managed[process.PID] = struct{}{}
		}
		for _, process := range captureBrowsers(owner.worktree, filepath.Join(db.DataDir(), "worktrees")) {
			if _, ok := managed[process.PID]; !ok {
				owner.unmanaged = append(owner.unmanaged, process)
			}
		}
	})
}

func (owner *sessionBrowserOwner) closeScope(reason string, includeUnmanaged bool) {
	if !owner.valid {
		return
	}
	owner.snapshot()
	var captured []browserproc.Process
	requested := false
	owner.managedOnce.Do(func() {
		captured = append(captured, owner.managed...)
		requested = requestBrowserClose(owner.policy.OwnershipDir)
	})
	if includeUnmanaged {
		owner.unmanagedOnce.Do(func() { captured = append(captured, owner.unmanaged...) })
	}
	uxlog.Log("[browsercleanup] close requested task=%s generation=%s reason=%s captured=%d graceful=%t", owner.policy.TaskID, owner.policy.Generation, reason, len(captured), requested)
	if len(captured) > 0 {
		go func() {
			browserCloseGrace()
			stopCapturedBrowsers(captured, browserproc.Options{})
		}()
	}
}

func (s *Session) closeBrowsersOnExit() {
	if s.browsers != nil {
		s.browsers.snapshot()
		if !s.browsers.preserve.Load() {
			s.browsers.close("natural_exit")
		}
	}
}

// Removal may happen after the session handle is gone. Read generation policies
// from the owned data directory, never from a task-provided path, and narrow
// attribution to the already captured browser set before sending close requests.
func requestWorktreeBrowserClose(worktree string, captured []browserproc.Process) ([]browserproc.Process, bool) {
	root := filepath.Join(db.DataDir(), "cache", "browser-jobs")
	tasks, err := os.ReadDir(root)
	if err != nil {
		return captured, false
	}
	requested := false
	for _, task := range tasks {
		if !task.IsDir() {
			continue
		}
		generations, err := os.ReadDir(filepath.Join(root, task.Name()))
		if err != nil {
			continue
		}
		for _, generation := range generations {
			if !generation.IsDir() {
				continue
			}
			p, err := readSessionBrowserPolicy(filepath.Join(root, task.Name(), generation.Name(), "policy.json"))
			if err != nil || p.Worktree == "" || canonicalBrowserPath(p.Worktree) != canonicalBrowserPath(worktree) {
				continue
			}
			managed := browserproc.AttributeManaged(captured, p.TaskID, p.Generation, p.OwnershipDir)
			for i := 0; i < len(captured); i++ {
				candidate := captured[i]
				for _, owned := range managed {
					if candidate.PID == owned.PID && candidate.Started == owned.Started {
						captured[i] = owned
					}
				}
			}
			ok := requestBrowserClose(p.OwnershipDir)
			requested = requested || ok
			uxlog.Log("[browsercleanup] removal close task=%s generation=%s captured=%d graceful=%t", p.TaskID, p.Generation, len(managed), ok)
		}
	}
	return captured, requested
}

func canonicalBrowserPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}
