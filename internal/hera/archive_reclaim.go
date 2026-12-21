package hera

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/mergesafety"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// ReclaimArchivedWorkers rechecks a coordinator's archive candidates and
// removes Git resources only after the session owner confirms retirement.
func ReclaimArchivedWorkers(ctx context.Context, d *db.DB, cfg config.Config, owner agent.HeraReclaimSessionOwner, rootID, roleID int64, callerTaskID string) string {
	candidates, err := d.HeraArchiveReclaimCandidates(rootID, roleID)
	if err != nil {
		uxlog.Log("[hera] archive reclaim: list subtree=%d failed: %v", rootID, err)
		return "- **reclaim deferred**: could not list archive candidates\n"
	}
	var out strings.Builder
	for i, c := range candidates {
		if ctx.Err() != nil {
			fmt.Fprintf(&out, "- **reclaim deferred**: %d candidate(s) left after the time budget; sweep again\n", len(candidates)-i)
			break
		}
		if c.TaskID == callerTaskID {
			continue
		}
		if err := d.SetMeta(c.TaskID, "hera_archive_reclaim", "attempted", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			uxlog.Log("[hera] archive reclaim: could not record attempt task=%s: %v", c.TaskID, err)
		}
		if err := reclaimArchivedWorker(ctx, d, cfg, owner, rootID, c); err != nil {
			fmt.Fprintf(&out, "- **reclaim deferred**: %s: %v\n", c.RoleName, err)
			uxlog.Log("[hera] archive reclaim: deferred task=%s: %v", c.TaskID, err)
			continue
		}
		fmt.Fprintf(&out, "- **reclaimed**: %s\n", c.RoleName)
		uxlog.Log("[hera] archive reclaim: reclaimed task=%s role=%d", c.TaskID, c.RoleID)
	}
	return out.String()
}

func reclaimArchivedWorker(ctx context.Context, d *db.DB, cfg config.Config, owner agent.HeraReclaimSessionOwner, rootID int64, c db.HeraArchiveReclaimCandidate) error {
	if c.Kind == db.ArchiveKindHandedOff && c.SettleNote != string(db.HandoffMerged) {
		return errors.New("waiting for the handed-off PR to be recorded as merged")
	}
	unlock, ok, err := d.TryLockSessionMutation(c.TaskID)
	if err != nil || !ok {
		return errors.New("session lifecycle is busy or unavailable")
	}
	defer unlock()
	release, ok, err := d.TryLockHeraReclaim(c.TaskID)
	if err != nil || !ok {
		return errors.New("binding admission is busy or unavailable")
	}
	defer release()
	task, err := checkArchiveReclaimCandidate(d, rootID, c)
	if err != nil {
		return err
	}
	if owner == nil {
		return errors.New("session owner unavailable")
	}
	if err := owner.CheckReclaimSessionRetired(task.ID); err != nil {
		return fmt.Errorf("session retirement unconfirmed: %w", err)
	}
	project := cfg.Projects[task.Project]
	repo := project.Path
	branch := agent.TaskGitCleanupBranch(task.Worktree, task.Branch)
	if repo == "" || branch == "" {
		return errors.New("managed Git repository or branch unavailable")
	}
	releaseRepo, ok, err := agent.TryLockTaskGitOwnership(ctx, repo)
	if err != nil || !ok {
		return errors.New("repository ownership is busy or unavailable")
	}
	defer releaseRepo()
	if err := checkArchiveGitOwnership(ctx, d, cfg, task, repo, branch); err != nil {
		return err
	}
	local, remote, origin, err := archiveBranchTips(ctx, repo, branch)
	if err != nil {
		return err
	}
	if local != "" || remote != "" {
		if err := confirmArchiveTipsLanded(ctx, d, cfg, task, c.OrchestratorID, branch, local, remote); err != nil {
			return err
		}
	}
	if _, err := checkArchiveReclaimCandidate(d, rootID, c); err != nil {
		return err
	}
	if local == "" && remote == "" && c.Kind == db.ArchiveKindForced {
		return errors.New("no branch tip available to verify forced archive")
	}
	if err := agent.RemoveLandedTaskGit(ctx, repo, task.Worktree, branch, local, remote, origin); err != nil {
		return err
	}
	pruned, err := d.PruneHeraArchivedTask(rootID, c)
	if err != nil {
		return fmt.Errorf("prune reclaimed task: %w", err)
	}
	if !pruned {
		return errors.New("task became ineligible for prune")
	}
	for _, path := range []string{agent.SessionLogPath(task.ID), agent.SessionSizePath(task.ID), agent.SessionSizesPath(task.ID)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			uxlog.Log("[hera] archive reclaim: could not remove session artifact task=%s: %v", task.ID, err)
		}
	}
	events.Emit(model.EventTypeTaskDeleted, task.ID, nil)
	return nil
}

func checkArchiveReclaimCandidate(d *db.DB, rootID int64, c db.HeraArchiveReclaimCandidate) (*model.Task, error) {
	current, err := d.HeraArchiveReclaimCandidates(rootID, c.RoleID)
	if err != nil || len(current) != 1 || current[0].ID != c.ID || current[0].SettleNote != c.SettleNote {
		return nil, errors.New("archive state or ownership changed")
	}
	task, err := d.Get(c.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Branch != c.Branch || task.IsResident() {
		return nil, errors.New("task branch changed or is protected")
	}
	if resident, err := d.IsResidentWorker(task.ID); err != nil || resident {
		return nil, errors.New("standing-team membership is protected or unreadable")
	}
	if open, err := d.HandoffHoldsBranch(agent.TaskGitCleanupBranch(task.Worktree, task.Branch)); err != nil || open {
		return nil, errors.New("handed-off branch is protected or unverifiable")
	}
	if pending, err := d.GraduationPendingErr(task.ID); err != nil || pending {
		return nil, errors.New("task graduation is pending or unverifiable")
	}
	if pending, err := d.HeraReclaimStopPending(task.ID); err != nil || pending {
		return nil, errors.New("session exit is unsettled or unverifiable")
	}
	if pending, err := d.HasUnsettledHeraNuke(task.ID); err != nil || pending {
		return nil, errors.New("task has an unsettled nuke or unverifiable reclaim state")
	}
	return task, nil
}

func checkArchiveGitOwnership(ctx context.Context, d *db.DB, cfg config.Config, task *model.Task, repo, branch string) error {
	identity, err := agent.TaskGitRepositoryID(ctx, repo)
	if err != nil {
		return err
	}
	tasks, err := d.Tasks()
	if err != nil {
		return err
	}
	for _, other := range tasks {
		if other.ID == task.ID {
			continue
		}
		if task.Worktree != "" && other.Worktree != "" && agent.SamePath(task.Worktree, other.Worktree) {
			return errors.New("another task owns this worktree")
		}
		if agent.TaskGitCleanupBranch(other.Worktree, other.Branch) != branch {
			continue
		}
		otherRepo, err := agent.TaskGitRepositoryIDForTask(ctx, other, cfg)
		if err != nil || otherRepo == "" || agent.SamePath(identity, otherRepo) {
			return errors.New("another task may own this branch")
		}
	}
	return nil
}

func archiveBranchTips(ctx context.Context, repo, branch string) (local, remote, origin string, err error) {
	ref := "refs/heads/" + branch
	local, code, err := agent.RunTaskGit(ctx, repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil && code != 1 {
		return "", "", "", err
	}
	remotes, _, err := agent.RunTaskGit(ctx, repo, "remote")
	if err != nil || !slices.Contains(strings.Fields(remotes), "origin") {
		return local, "", "", err
	}
	origin = agent.TaskGitOriginStamp(ctx, repo)
	fetch, _, fetchErr := agent.RunTaskGit(ctx, repo, "remote", "get-url", "--all", "origin")
	push, _, pushErr := agent.RunTaskGit(ctx, repo, "remote", "get-url", "--push", "--all", "origin")
	if origin == "" || fetchErr != nil || pushErr != nil || fetch != push || strings.Contains(fetch, "\n") {
		return "", "", "", errors.New("could not establish a single origin for branch reclaim")
	}
	out, code, err := agent.RunTaskGit(ctx, repo, "ls-remote", "--exit-code", "--heads", "origin", ref)
	if code == 2 {
		return local, "", origin, nil
	}
	fields := strings.Fields(out)
	if err != nil || len(fields) != 2 || fields[1] != ref || origin != agent.TaskGitOriginStamp(ctx, repo) {
		return "", "", "", errors.New("origin branch tip is unavailable")
	}
	return local, fields[0], origin, nil
}

func confirmArchiveTipsLanded(ctx context.Context, d *db.DB, cfg config.Config, task *model.Task, orchID int64, branch string, tips ...string) error {
	project := cfg.Projects[task.Project]
	defaultShort, defaultRef, err := gitutil.ResolveDefaultBranch(project.Path, project.Branch)
	if err != nil || defaultRef == branch || strings.HasSuffix(defaultRef, "/"+branch) {
		return errors.New("project default branch is unavailable or matches the task branch")
	}
	if archiveTipsContained(ctx, project.Path, defaultRef, tips) {
		return nil
	}
	repoSlug, _ := gitutil.ResolveDefaultRepo(ctx, project.Path)
	verdict, err := mergesafety.Classify(ctx, mergesafety.Params{RepoDir: project.Path, RepoSlug: repoSlug,
		Branch: branch, DefaultRef: defaultRef, DefaultShort: defaultShort, TaskCreatedAt: task.CreatedAt})
	if err == nil && verdict.Safe && archiveTipsContained(ctx, project.Path, verdict.MergedHead, tips) {
		return nil
	}
	if archiveTipsInferred(ctx, d, cfg, task, project.Path, orchID, tips) {
		return nil
	}
	return errors.New("current local or origin branch tip is not confirmed landed")
}

func archiveTipsInferred(ctx context.Context, d *db.DB, cfg config.Config, task *model.Task, repoDir string, orchID int64, tips []string) bool {
	// A merged coordinator or stack tip is only evidence when it actually
	// contains the worker's verified tips. Popup Tier C alone cannot prove it.
	if orch, err := d.HeraOrchestrator(orchID); err == nil {
		if coord, ok, err := d.CoordinatorTaskForOrchestrator(orch.Name); err == nil && ok && coord.Project == task.Project &&
			archiveTipsInMergedTask(ctx, cfg, coord, repoDir, tips) {
			return true
		}
	}
	all, err := d.Tasks()
	if err != nil {
		return false
	}
	repo, err := agent.CaptureTaskGitRepository(ctx, repoDir)
	if err != nil {
		return false
	}
	stackTip, ok := mergesafety.ResolveStackTip(task, StackTasksInRepository(ctx, cfg, repo, all))
	return ok && stackTip.ID != task.ID && archiveTipsInMergedTask(ctx, cfg, stackTip, repoDir, tips)
}

func archiveTipsInMergedTask(ctx context.Context, cfg config.Config, task *model.Task, repo string, tips []string) bool {
	verdict, err := mergesafety.ClassifyTask(ctx, cfg, task)
	return err == nil && verdict.Safe && archiveTipsContained(ctx, repo, verdict.MergedHead, tips)
}

func archiveTipsContained(ctx context.Context, repo, landed string, tips []string) bool {
	if landed == "" {
		return false
	}
	for _, tip := range tips {
		if tip == "" || tip == landed {
			continue
		}
		if _, _, err := agent.RunTaskGit(ctx, repo, "merge-base", "--is-ancestor", "--", tip, landed); err != nil {
			return false
		}
	}
	return true
}
