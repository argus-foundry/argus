package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// A flat task branch cannot be created where Hera branches already use the
// same name as a ref directory, so the task moves to the next suffix.
func TestCreateWorktree_NameIsBranchNamespace(t *testing.T) {
	for _, tc := range []struct {
		name     string
		branches []string
		pack     bool
		task     string
		want     string
	}{
		{"coordinator branch", []string{"argus/tokentown/coord-tokentown"}, false, "tokentown", "tokentown-1"},
		{"packed refs", []string{"argus/tokentown/coord-tokentown"}, true, "tokentown", "tokentown-1"},
		{"case differs", []string{"argus/tokentown/coord-tokentown"}, false, "TokenTown", "TokenTown-1"},
		{"suffix also taken", []string{"argus/foo/a", "argus/foo-1/b"}, false, "foo", "foo-2"},
		{"similar name is free", []string{"argus/foo-bar/baz"}, false, "foo", "foo"},
		{"existing leaf is reused", []string{"argus/foo"}, false, "foo", "foo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := initGitRepo(t)
			for _, b := range tc.branches {
				namespaceGit(t, repo, "branch", b)
			}
			if tc.pack {
				namespaceGit(t, repo, "pack-refs", "--all")
			}
			path, name, branch, err := CreateWorktree(repo, "proj", tc.task, "", "")
			if err != nil {
				t.Fatal(err)
			}
			testutil.Equal(t, name, tc.want)
			testutil.Equal(t, branch, "argus/"+tc.want)
			testutil.Equal(t, path, WorktreeDir("proj", tc.want))
			testutil.Equal(t, namespaceGit(t, path, "symbolic-ref", "--short", "HEAD"), branch)
			for _, b := range tc.branches {
				namespaceGit(t, repo, "rev-parse", "--verify", "refs/heads/"+b)
			}
		})
	}
}

func TestBranchIsNamespace_ProbeFailsOpen(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ux.log")
	testutil.NoError(t, uxlog.Init(logPath))
	t.Cleanup(uxlog.Close)
	testutil.Equal(t, branchIsNamespace(t.TempDir(), "argus/foo"), false)
	logged, err := os.ReadFile(logPath)
	testutil.NoError(t, err)
	testutil.Contains(t, string(logged), "branch clash check failed")
}
