// Package browserruntime delivers the exact managed browser adapter and its
// generation-scoped policy. Launch never installs or silently upgrades packages.
package browserruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/argus-foundry/argus/internal/model"
)

const CacheID = "playwright-mcp-0.0.86-pw-1.66.0-alpha-2026-11-18-r1255-v1"
const PolicyEnv = "ARGUS_BROWSER_POLICY_FILE"

// Policy contains only non-secret launch identity and finite lifecycle settings.
type Policy struct {
	Version            int    `json:"version"`
	TaskID             string `json:"taskId"`
	Worktree           string `json:"worktree"`
	Generation         string `json:"generation"`
	IdleTimeoutSeconds int    `json:"idleTimeoutSeconds"`
	Sandboxed          bool   `json:"sandboxed"`
	BrowsersPath       string `json:"browsersPath"`
	OwnershipDir       string `json:"ownershipDir"`
}

func CacheDir(dataDir string) string {
	return filepath.Join(dataDir, "cache", "browser-runtime", CacheID+"-"+embeddedAssetDigest)
}

func safeComponent(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func (p Policy) Validate(path string) error {
	if p.Version != 1 || !safeComponent(p.TaskID) || !safeComponent(p.Generation) {
		return errors.New("managed browser policy has invalid version or identity")
	}
	if p.IdleTimeoutSeconds < 60 || p.IdleTimeoutSeconds > 3600 {
		return errors.New("managed browser idle timeout must be between 60 and 3600 seconds")
	}
	if !filepath.IsAbs(path) || !filepath.IsAbs(p.BrowsersPath) || p.OwnershipDir != filepath.Join(filepath.Dir(path), "owners") {
		return errors.New("managed browser policy has invalid bundle or ownership directory")
	}
	return nil
}

// CreatePolicy creates a new private generation for each launch. Its files must
// survive until the session owner has finished generation-scoped browser cleanup.
func CreatePolicy(dataDir, taskID, worktree string, timeout int, sandboxed bool) (Policy, string, error) {
	if !safeComponent(taskID) {
		return Policy{}, "", errors.New("managed browser requires a valid task identity")
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return Policy{}, "", err
	}
	generation := model.GenerateSessionID()
	dir := filepath.Join(dataDir, "cache", "browser-jobs", taskID, generation)
	path := filepath.Join(dir, "policy.json")
	p := Policy{Version: 1, TaskID: taskID, Worktree: worktree, Generation: generation, IdleTimeoutSeconds: timeout,
		Sandboxed: sandboxed, BrowsersPath: filepath.Join(CacheDir(dataDir), "browsers"), OwnershipDir: filepath.Join(dir, "owners")}
	if err := p.Validate(path); err != nil {
		return Policy{}, "", err
	}
	if err := privateDirs(dataDir, dir); err != nil {
		return Policy{}, "", err
	}
	if err := os.Mkdir(p.OwnershipDir, 0o700); err != nil {
		return Policy{}, "", err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return Policy{}, "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Policy{}, "", err
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	return p, path, errors.Join(werr, cerr)
}

func ReadPolicy(path string) (Policy, error) {
	var p Policy
	info, err := os.Lstat(path)
	if err != nil {
		return p, errors.New("managed browser policy is unavailable; start a fresh Argus task session")
	}
	if !info.Mode().IsRegular() || info.Size() > 16384 {
		return p, errors.New("invalid managed browser policy file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return p, errors.New("cannot read managed browser policy")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil {
		return p, errors.New("invalid managed browser policy JSON")
	}
	return p, p.Validate(path)
}

// SetSandboxed finalizes policy against the actual launch wrapper. This runs
// before cmd.Start; atomic replacement never exposes partially-written JSON.
func SetSandboxed(path string, sandboxed bool) error {
	p, err := ReadPolicy(path)
	if err != nil {
		return err
	}
	p.Sandboxed = sandboxed
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".policy-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, werr := f.Write(b)
	if err := errors.Join(werr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// privateDirs canonicalizes the caller's trusted data root, then checks every
// controlled descendant, even when the final directory already exists. System
// aliases such as macOS /var remain valid; task-created cache symlinks do not.
func privateDirs(root, dir string) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("managed browser directory is outside its trusted root")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	for _, component := range strings.Split(rel, string(filepath.Separator)) {
		canonical = filepath.Join(canonical, component)
		if err := os.Mkdir(canonical, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := os.Lstat(canonical)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("managed browser directory is not a real directory")
		}
	}
	return nil
}

func materialize(root, dir string, source fs.FS) error {
	if err := privateDirs(root, dir); err != nil {
		return err
	}
	return fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "." {
			return nil
		}
		if strings.Contains(name, "\\") || !fs.ValidPath(name) || entry.Type()&os.ModeSymlink != 0 {
			return errors.New("invalid embedded runtime asset")
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if entry.IsDir() {
			return privateDirs(root, path)
		}
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		if info, err := os.Lstat(path); err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("managed runtime asset %s is not a regular file", name)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, b) {
				return fmt.Errorf("managed runtime asset %s differs; reinstall this Argus runtime", name)
			}
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, werr := f.Write(b)
		return errors.Join(werr, f.Close())
	})
}
