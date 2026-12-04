package browserruntime

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func bundleRelativePath(platform string, headed bool) (string, error) {
	var suffix string
	switch platform {
	case "darwin-arm64":
		suffix = "mac-arm64"
	case "darwin-amd64":
		suffix = "mac-x64"
	case "linux-arm64":
		suffix = "linux-arm64"
	case "linux-amd64":
		suffix = "linux64"
	default:
		return "", errors.New("unsupported managed browser platform")
	}
	if !headed {
		return filepath.Join("chromium_headless_shell-1255", "chrome-headless-shell-"+suffix, "chrome-headless-shell"), nil
	}
	if strings.HasPrefix(platform, "darwin-") {
		return filepath.Join("chromium-1255", "chrome-"+suffix, "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing"), nil
	}
	return filepath.Join("chromium-1255", "chrome-"+suffix, "chrome"), nil
}

// Executable resolves only the selected pinned bundle. Canonical path equality
// rejects symlink redirection to branded Chrome or another cache revision.
func Executable(p Policy, headed bool) (string, error) {
	rel, err := bundleRelativePath(runtime.GOOS+"-"+runtime.GOARCH, headed)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(p.BrowsersPath)
	if err != nil {
		return "", errors.New("pinned Chromium revision 1255 is missing; run argus browser install")
	}
	expected := filepath.Join(root, rel)
	actual, err := filepath.EvalSymlinks(expected)
	if err != nil || actual != expected {
		return "", errors.New("pinned Chromium revision 1255 is missing or invalid; run argus browser install")
	}
	fi, err := os.Stat(actual)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
		return "", errors.New("pinned Chromium executable is unavailable")
	}
	return actual, nil
}
