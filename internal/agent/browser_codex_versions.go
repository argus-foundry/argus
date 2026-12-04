package agent

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

func codexBrowserPluginEnabled(config codexBrowserConfig, id string) bool {
	if enabled := config.Plugins[id].Enabled; enabled != nil {
		return *enabled
	}
	if enabled := config.Plugins["_default"].Enabled; enabled != nil {
		return *enabled
	}
	return true
}

// Codex 0.173.0 core-plugin-common/src/installed.rs: local wins; otherwise
// select the last valid directory after semantic-version/lexical ordering.
func activeCodexBrowserPlugin(base string) (string, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", errors.New("browser automation unavailable: cannot inspect plugin versions")
	}
	var versions []string
	for _, entry := range entries {
		version := entry.Name()
		if !entry.IsDir() || !validCodexBrowserVersion(version) {
			continue
		}
		if version == "local" {
			return filepath.Join(base, version), nil
		}
		versions = append(versions, version)
	}
	if len(versions) == 0 {
		return "", nil
	}
	slices.SortFunc(versions, compareCodexBrowserVersions)
	return filepath.Join(base, versions[len(versions)-1]), nil
}

func validCodexBrowserVersion(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.+", c)) {
			return false
		}
	}
	return true
}

func strictCodexSemver(s string) bool {
	if !semver.IsValid("v" + s) {
		return false
	}
	core, _, _ := strings.Cut(s, "-")
	core, _, _ = strings.Cut(core, "+")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			return false
		}
	}
	return true
}

func compareCodexBrowserVersions(a, b string) int {
	if !strictCodexSemver(a) || !strictCodexSemver(b) {
		return strings.Compare(a, b)
	}
	if n := semver.Compare("v"+a, "v"+b); n != 0 {
		return n
	}
	// Rust semver's total ordering includes build metadata. Numeric components
	// compare by value, then length (so 1 < 01), before textual components.
	_, am, _ := strings.Cut(a, "+")
	_, bm, _ := strings.Cut(b, "+")
	ap, bp := strings.Split(am, "."), strings.Split(bm, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		x, y := ap[i], bp[i]
		xnum, ynum := decimalBrowserVersionPart(x), decimalBrowserVersionPart(y)
		if xnum != ynum {
			if xnum {
				return -1
			}
			return 1
		}
		if xnum {
			xv, yv := strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if n := cmp.Compare(len(xv), len(yv)); n != 0 {
				return n
			}
			if n := strings.Compare(xv, yv); n != 0 {
				return n
			}
			if n := cmp.Compare(len(x), len(y)); n != 0 {
				return n
			}
		} else if n := strings.Compare(x, y); n != 0 {
			return n
		}
	}
	return cmp.Compare(len(ap), len(bp))
}

func decimalBrowserVersionPart(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
