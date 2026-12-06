package agent

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRemoteBranchKeeperGuardsEveryDelete(t *testing.T) {
	const branch = "argus/held"
	run := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=T", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	setup := func(t *testing.T) (repo, origin string) {
		root := t.TempDir()
		repo, origin = filepath.Join(root, "repo"), filepath.Join(root, "origin.git")
		run(t, root, "init", "-b", "master", repo)
		run(t, root, "init", "--bare", origin)
		run(t, repo, "commit", "--allow-empty", "-m", "init")
		run(t, repo, "remote", "add", "origin", origin)
		run(t, repo, "push", "origin", "master:"+branch)
		return repo, origin
	}
	onOrigin := func(origin string) bool {
		return exec.Command("git", "-C", origin, "rev-parse", "--verify", "--quiet", branch).Run() == nil
	}

	deletes := map[string]func(repo, tip string){
		"best effort": func(repo, _ string) { DeleteRemoteBranch(repo, branch) },
		"checked":     func(repo, _ string) { CleanupTaskGitContext(context.Background(), "", branch, repo) },
		"leased":      func(repo, tip string) { _ = DeleteRemoteBranchContext(context.Background(), repo, branch, tip) },
	}
	keepers := map[string]func(string) (bool, error){
		"held":         func(b string) (bool, error) { return b == branch, nil },
		"check failed": func(string) (bool, error) { return false, errors.New("db closed") },
	}
	for dname, del := range deletes {
		for kname, keep := range keepers {
			t.Run(dname+"/"+kname, func(t *testing.T) {
				repo, origin := setup(t)
				out, err := exec.Command("git", "-C", repo, "rev-parse", "master").Output()
				testutil.NoError(t, err)
				SetRemoteBranchKeeper(keep)
				t.Cleanup(func() { SetRemoteBranchKeeper(nil) })
				del(repo, string(out[:40]))
				testutil.True(t, onOrigin(origin))
				// Control: without the keeper the same call does delete.
				SetRemoteBranchKeeper(nil)
				del(repo, string(out[:40]))
				testutil.Equal(t, onOrigin(origin), false)
			})
		}
	}
}
