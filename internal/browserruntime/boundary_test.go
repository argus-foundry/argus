package browserruntime

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRuntimeCacheIdentityTracksAdapterBytes(t *testing.T) {
	a := fstest.MapFS{"cli.mjs": {Data: []byte("old adapter")}, "package.json": {Data: []byte("same package pins")}}
	b := fstest.MapFS{"cli.mjs": {Data: []byte("new adapter")}, "package.json": {Data: []byte("same package pins")}}
	old, err := assetDigest(a)
	testutil.NoError(t, err)
	next, err := assetDigest(b)
	testutil.NoError(t, err)
	testutil.False(t, old == next)
	again, err := assetDigest(a)
	testutil.NoError(t, err)
	testutil.Equal(t, again, old)
	testutil.Contains(t, CacheDir(t.TempDir()), CacheID+"-"+embeddedAssetDigest)
	root := t.TempDir()
	_, err = Materialize(root)
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(filepath.Join(CacheDir(root), "cli.mjs"), []byte("stale adapter"), 0600))
	_, err = Materialize(root)
	testutil.Error(t, err)
}

func TestRuntimeRejectsSymlinkedCacheAncestor(t *testing.T) {
	root, redirected := t.TempDir(), t.TempDir()
	// The entire runtime leaf already exists: checking only that leaf used to
	// accept the symlinked controlled cache ancestor and write outside root.
	testutil.NoError(t, os.MkdirAll(filepath.Join(redirected, "browser-runtime", filepath.Base(CacheDir(root))), 0700))
	testutil.NoError(t, os.Symlink(redirected, filepath.Join(root, "cache")))
	_, err := Materialize(root)
	testutil.Error(t, err)
	_, err = os.Stat(filepath.Join(redirected, "browser-runtime", filepath.Base(CacheDir(root)), "cli.mjs"))
	testutil.True(t, os.IsNotExist(err))
	_, _, err = CreatePolicy(root, "task", root, 300, true)
	testutil.Error(t, err)
}

func TestRuntimeAllowsCanonicalTrustedRootAlias(t *testing.T) {
	root, aliases := t.TempDir(), t.TempDir()
	alias := filepath.Join(aliases, "data")
	testutil.NoError(t, os.Symlink(root, alias))
	_, err := Materialize(alias)
	testutil.NoError(t, err)
	_, _, err = CreatePolicy(alias, "task", root, 300, true)
	testutil.NoError(t, err)
}

func TestExecutableRejectsMissingRedirectedAndNonExecutableBundles(t *testing.T) {
	for _, mode := range []string{"missing", "redirected", "nonexecutable", "valid"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			p := Policy{BrowsersPath: root}
			rel, err := bundleRelativePath(runtime.GOOS+"-"+runtime.GOARCH, false)
			testutil.NoError(t, err)
			path := filepath.Join(root, rel)
			if mode != "missing" {
				testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
				if mode == "redirected" {
					other := filepath.Join(root, "other-chrome")
					testutil.NoError(t, os.WriteFile(other, []byte("fixture"), 0700))
					testutil.NoError(t, os.Symlink(other, path))
				} else {
					perm := os.FileMode(0700)
					if mode == "nonexecutable" {
						perm = 0600
					}
					testutil.NoError(t, os.WriteFile(path, []byte("fixture"), perm))
				}
			}
			got, err := Executable(p, false)
			if mode == "valid" {
				testutil.NoError(t, err)
				canonical, e := filepath.EvalSymlinks(path)
				testutil.NoError(t, e)
				testutil.Equal(t, got, canonical)
			} else {
				testutil.Error(t, err)
				testutil.Equal(t, got, "")
			}
		})
	}
}

func TestPolicyFinalizationAndInvalidReads(t *testing.T) {
	root := t.TempDir()
	_, path, err := CreatePolicy(root, "task", root, 300, false)
	testutil.NoError(t, err)
	testutil.Contains(t, path, filepath.Join("cache", "browser-jobs"))
	testutil.NoError(t, SetSandboxed(path, true))
	p, err := ReadPolicy(path)
	testutil.NoError(t, err)
	testutil.True(t, p.Sandboxed)
	testutil.NoError(t, SetSandboxed(path, false))
	p, err = ReadPolicy(path)
	testutil.NoError(t, err)
	testutil.False(t, p.Sandboxed)
	info, err := os.Stat(path)
	testutil.NoError(t, err)
	testutil.Equal(t, info.Mode().Perm(), os.FileMode(0600))
	for _, body := range []string{"{", `{"version":1,"unknown":true}`} {
		t.Run(body, func(t *testing.T) {
			testutil.NoError(t, os.WriteFile(path, []byte(body), 0600))
			_, err := ReadPolicy(path)
			testutil.Error(t, err)
			testutil.Error(t, SetSandboxed(path, true))
		})
	}
	_, err = ReadPolicy(root)
	testutil.Error(t, err)
	_, err = ReadPolicy(filepath.Join(root, "missing"))
	testutil.Error(t, err)
}

func TestInstallUsesLockedPackagesAndSanitizesErrors(t *testing.T) {
	for _, fail := range []string{"", "npm", "node", "missing"} {
		t.Run(fail, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			marker := filepath.Join(root, "commands")
			for _, name := range []string{"npm", "node"} {
				if fail == "missing" {
					continue
				}
				script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$INSTALL_TEST_MARKER\"\n"
				if fail == name {
					script += "echo 'sensitive-upstream-detail' >&2\nexit 1\n"
				}
				testutil.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0700))
			}
			t.Setenv("PATH", bin)
			t.Setenv("INSTALL_TEST_MARKER", marker)
			var output bytes.Buffer
			err := Install(context.Background(), root, &output)
			if fail == "" {
				testutil.NoError(t, err)
				commands, e := os.ReadFile(marker)
				testutil.NoError(t, e)
				testutil.Contains(t, string(commands), "ci --omit=dev --ignore-scripts --no-audit --no-fund --registry=https://registry.npmjs.org")
				testutil.Contains(t, string(commands), "install chromium")
				testutil.Contains(t, output.String(), CacheID)
			} else {
				testutil.Error(t, err)
				testutil.False(t, strings.Contains(err.Error(), "sensitive-upstream-detail"))
			}
			testutil.False(t, strings.Contains(output.String(), "sensitive-upstream-detail"))
		})
	}
}

type installFailWriter struct{ remaining int }

func (w *installFailWriter) Write(p []byte) (int, error) {
	if w.remaining == 0 {
		return 0, io.ErrClosedPipe
	}
	w.remaining--
	return len(p), nil
}

func TestInstallReportsProgressWriteFailure(t *testing.T) {
	for _, writes := range []int{0, 2} {
		t.Run(fmt.Sprint(writes), func(t *testing.T) {
			bin := t.TempDir()
			for _, name := range []string{"node", "npm"} {
				testutil.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0700))
			}
			t.Setenv("PATH", bin)
			err := Install(context.Background(), t.TempDir(), &installFailWriter{remaining: writes})
			testutil.ErrorIs(t, err, io.ErrClosedPipe)
		})
	}
}

type unreadableAssetFS struct{ fs.FS }

func (unreadableAssetFS) ReadFile(string) ([]byte, error) { return nil, fs.ErrPermission }

type unavailableAssetFS struct{}

func (unavailableAssetFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func TestRuntimeAssetReadErrorsFailClosed(t *testing.T) {
	for _, scenario := range []string{"walk", "read"} {
		t.Run(scenario, func(t *testing.T) {
			var source fs.FS = fstest.MapFS{"cli.mjs": {Data: []byte("adapter")}}
			want := fs.ErrPermission
			if scenario == "read" {
				source = unreadableAssetFS{source}
			} else {
				source = unavailableAssetFS{}
			}
			digest, err := assetDigest(source)
			testutil.Equal(t, digest, "")
			testutil.ErrorIs(t, err, want)
			root := t.TempDir()
			err = materialize(root, root, source)
			testutil.ErrorIs(t, err, want)
			_, err = os.Stat(filepath.Join(root, "cli.mjs"))
			testutil.True(t, os.IsNotExist(err))
		})
	}
}

func TestRuntimeRejectsInvalidAssetAndDirectoryBoundaries(t *testing.T) {
	for _, scenario := range []string{"outside root", "root file", "cache file", "asset directory", "asset symlink", "asset backslash"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "cache")
			source := fstest.MapFS{"cli.mjs": {Data: []byte("adapter")}}
			switch scenario {
			case "outside root":
				dir = t.TempDir()
			case "root file":
				root = filepath.Join(root, "file")
				testutil.NoError(t, os.WriteFile(root, nil, 0600))
				dir = filepath.Join(root, "cache")
			case "cache file":
				testutil.NoError(t, os.WriteFile(dir, nil, 0600))
			case "asset directory":
				testutil.NoError(t, os.MkdirAll(filepath.Join(dir, "cli.mjs"), 0700))
			case "asset symlink":
				source["cli.mjs"].Mode = fs.ModeSymlink
			case "asset backslash":
				source = fstest.MapFS{"bad\\asset": {Data: []byte("adapter")}}
			}
			testutil.Error(t, materialize(root, dir, source))
		})
	}
}
