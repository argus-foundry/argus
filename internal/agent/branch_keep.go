package agent

import (
	"sync/atomic"

	"github.com/argus-foundry/argus/internal/uxlog"
)

var remoteBranchKeeper atomic.Pointer[func(branch string) (bool, error)]

// SetRemoteBranchKeeper installs the check every remote-branch delete in this
// package consults first (a handed-off PR's branch must outlive cleanup:
// deleting it closes the PR). nil removes it.
func SetRemoteBranchKeeper(keep func(branch string) (bool, error)) {
	if keep == nil {
		remoteBranchKeeper.Store(nil)
		return
	}
	remoteBranchKeeper.Store(&keep)
}

// keepRemoteBranch reports whether origin's branch must be left alone. A
// failed check keeps it: a stale branch is recoverable, a closed PR is not
// noticed.
func keepRemoteBranch(branch string) bool {
	keep := remoteBranchKeeper.Load()
	if keep == nil {
		return false
	}
	held, err := (*keep)(branch)
	if err != nil {
		uxlog.Log("[worktree] keeping remote branch %q: handoff check failed: %v", branch, err)
		return true
	}
	if held {
		uxlog.Log("[worktree] keeping remote branch %q: handed-off PR has not merged", branch)
	}
	return held
}
