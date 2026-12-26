package api

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// localFileLog reaches the daemon log too: the daemon never calls uxlog.Init,
// so uxlog.Log alone is silent there.
func localFileLog(format string, args ...any) {
	uxlog.Log(format, args...)
	slog.Info(fmt.Sprintf(format, args...)) //nolint:gosec // G706: internal diagnostics
}

// addExtraWriteRoots adds every configured sandbox.extra_write entry, global
// and per project, to roots. It deliberately does not use
// agent.SandboxWriteRoots, which also grants all of /tmp and /var/folders.
// An entry may be a directory or a single file.
func addExtraWriteRoots(roots map[string]string, home string, tempDirs []string, cfg config.Config) {
	entries := slices.Clone(cfg.Sandbox.ExtraWrite)
	for _, project := range cfg.Projects {
		entries = append(entries, project.Sandbox.ExtraWrite...)
	}
	protected := []string{home, filepath.Join(home, ".argus"), filepath.Join(home, ".config"), filepath.Join(home, "Library")}
	protected = append(protected, tempDirs...)
	for _, path := range slices.Clone(protected) {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			protected = append(protected, real)
		}
	}
	// Aliases the system or the user's home setup own, not an agent.
	trusted := append([]string{home, "/tmp", "/var", "/etc"}, tempDirs...)
	slices.Sort(entries)
	for _, entry := range slices.Compact(entries) {
		written, real, reason := extraWriteRoot(entry, home, protected, trusted)
		if reason != "" {
			localFileLog("[local-files] skipped extra_write entry %q: %s", entry, reason)
			continue
		}
		if written != "" {
			roots[written], roots[real] = real, real
		}
	}
}

// canonicalEntry resolves only the trusted base of path: the longest of
// trusted that contains it.
func canonicalEntry(path string, trusted []string) string {
	base := ""
	for _, dir := range trusted {
		dir = filepath.Clean(dir)
		if len(dir) > len(base) && withinLocalFileRoot(path, dir) {
			base = dir
		}
	}
	if base == "" {
		return path
	}
	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		return path
	}
	return real + path[len(base):]
}

// extraWriteRoot validates one entry, returning its written and physical
// spellings or why it is skipped. A blank entry returns nothing.
func extraWriteRoot(entry, home string, protected, trusted []string) (written, real, reason string) {
	written = strings.TrimSpace(entry)
	if written == "" {
		return "", "", ""
	}
	if written == "~" || strings.HasPrefix(written, "~/") {
		written = home + written[1:]
	}
	if !filepath.IsAbs(written) || slices.Contains(strings.Split(written, "/"), "..") {
		return "", "", "not an absolute or ~/ path"
	}
	written = filepath.Clean(written)
	if written == "/" {
		return "", "", "too broad"
	}
	real = canonicalEntry(written, trusted)
	info, err := os.Lstat(real)
	if err != nil {
		return "", "", "does not exist"
	}
	// An agent that can write any folder on the way could otherwise repoint
	// the scope, so no component below a trusted base may be a symlink.
	if resolved, err := filepath.EvalSymlinks(real); err != nil || resolved != real {
		return "", "", "passes through a symlink"
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", "", "not a file or directory"
	}
	for _, path := range []string{written, real} {
		if filepath.Dir(path) == "/" || withinFold(path, "/System") {
			return "", "", "too broad"
		}
		for _, keep := range protected {
			if pathAtOrAbove(path, keep) {
				return "", "", "too broad: contains " + keep
			}
		}
	}
	return written, real, ""
}

// localFileDenied reports whether path is at or below a deny_read entry.
func localFileDenied(path string, denied []string) bool {
	for _, deny := range denied {
		if !filepath.IsAbs(deny) {
			continue
		}
		if withinFold(path, deny) || pathAtOrAbove(deny, path) {
			return true
		}
	}
	return false
}

// withinFold is lexical containment ignoring letter case, as the default macOS
// filesystem does.
func withinFold(path, root string) bool {
	root = strings.TrimSuffix(strings.ToLower(filepath.Clean(root)), "/")
	path = strings.ToLower(path)
	return path == root || strings.HasPrefix(path, root+"/")
}

// pathAtOrAbove reports whether dir is path or one of its ancestors, by name
// (ignoring case) or by file identity, which also sees through aliases.
func pathAtOrAbove(dir, path string) bool {
	info, statErr := os.Stat(dir)
	for {
		if strings.EqualFold(dir, path) {
			return true
		}
		if statErr == nil {
			if other, err := os.Stat(path); err == nil && os.SameFile(info, other) {
				return true
			}
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}
