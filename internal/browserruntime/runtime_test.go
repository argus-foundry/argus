package browserruntime

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestPolicyGeneration(t *testing.T) {
	root := t.TempDir()
	a, path, err := CreatePolicy(root, "task-1", root, 300, true)
	testutil.NoError(t, err)
	b, second, err := CreatePolicy(root, "task-1", root, 60, false)
	testutil.NoError(t, err)
	testutil.Equal(t, a.Generation == b.Generation, false)
	testutil.Equal(t, path == second, false)
	testutil.Equal(t, a.Sandboxed, true)
	testutil.Equal(t, a.BrowsersPath, filepath.Join(CacheDir(root), "browsers"))
	got, err := ReadPolicy(path)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, got, a)
	info, err := os.Stat(path)
	testutil.NoError(t, err)
	testutil.Equal(t, info.Mode().Perm(), os.FileMode(0o600))
	for _, id := range []string{"", "../escape", "/absolute", "a/b"} {
		t.Run(id, func(t *testing.T) {
			_, _, err := CreatePolicy(root, id, root, 300, true)
			testutil.Error(t, err)
		})
	}
}

func TestInvalidPolicy(t *testing.T) {
	root := t.TempDir()
	p, path, err := CreatePolicy(root, "task", root, 300, true)
	testutil.NoError(t, err)
	for _, tc := range []struct {
		name  string
		alter func(*Policy)
	}{
		{"version", func(p *Policy) { p.Version = 2 }},
		{"timeout", func(p *Policy) { p.IdleTimeoutSeconds = 0 }},
		{"relative bundle", func(p *Policy) { p.BrowsersPath = "relative" }},
		{"outside ownership", func(p *Policy) { p.OwnershipDir = t.TempDir() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := p
			tc.alter(&q)
			testutil.Error(t, q.Validate(path))
		})
	}
}

func TestMaterializeRefusesModifiedOrSymlinkAssets(t *testing.T) {
	assets := fstest.MapFS{"cli.mjs": &fstest.MapFile{Data: []byte("export {};\n")}}
	root := t.TempDir()
	testutil.NoError(t, materialize(root, root, assets))
	testutil.NoError(t, materialize(root, root, assets))
	testutil.NoError(t, os.WriteFile(filepath.Join(root, "cli.mjs"), []byte("changed"), 0o600))
	testutil.Error(t, materialize(root, root, assets))
	testutil.NoError(t, os.Remove(filepath.Join(root, "cli.mjs")))
	target := filepath.Join(t.TempDir(), "other")
	testutil.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))
	testutil.NoError(t, os.Symlink(target, filepath.Join(root, "cli.mjs")))
	testutil.Error(t, materialize(root, root, assets))
	b, err := os.ReadFile(target)
	testutil.NoError(t, err)
	testutil.Equal(t, string(b), "keep")
}
