package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// RemoveLandedTaskGit removes only the Git state the caller verified. The
// caller holds the task and repository ownership locks. Git's non-forced
// removal and compare-and-delete protect edits and ref changes after preflight.
func RemoveLandedTaskGit(ctx context.Context, repo, worktree, branch, localTip, remoteTip, origin string) error {
	unlock, err := lockRepoContext(ctx, repo)
	if err != nil {
		return err
	}
	defer unlock()
	if !strings.HasPrefix(branch, "argus/") || testGuard(worktree) {
		return errors.New("worktree or branch is outside Argus ownership")
	}
	if worktree != "" {
		path, err := checkedTaskWorktree(ctx, worktree, repo)
		if err == nil {
			head, _, err := RunTaskGit(ctx, path, "symbolic-ref", "HEAD")
			if err != nil || head != "refs/heads/"+branch || localTip == "" || TaskGitBranchTip(ctx, path, branch) != localTip {
				return errors.New("worktree checkout changed")
			}
			dirty, _, err := RunTaskGit(ctx, path, "status", "--porcelain=v1", "--untracked-files=all", "--ignore-submodules=none")
			if err != nil || dirty != "" {
				return errors.New("worktree is dirty or unreadable")
			}
			stopDevStackFor(path)
			stopBrowsersFor(path)
			if _, _, err := RunTaskGit(ctx, repo, "worktree", "remove", path); err != nil {
				return fmt.Errorf("remove clean worktree: %w", err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if localTip != "" && !deleteStackedLocalBranch(ctx, repo, branch, localTip) {
		return errors.New("local branch changed or is in use")
	}
	if remoteTip != "" {
		if err := DeleteRemoteBranchAtOrigin(ctx, repo, branch, remoteTip, origin); err != nil && !errors.Is(err, ErrRemoteBranchGone) {
			return err
		}
		if present, err := remoteBranchExists(ctx, repo, "refs/heads/"+branch); err != nil || present {
			return errors.New("origin branch removal could not be confirmed")
		}
	}
	return VerifyResidentLocalRemoval(ctx, worktree, branch, repo)
}
