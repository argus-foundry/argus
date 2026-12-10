package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestMakeInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX install scripts")
	}
	for _, tc := range []struct {
		name, target, platform, arch, osVersion, sdk, wantOutput string
		goFails, swiftFails, haveOld, wantHelper, useGopath      bool
	}{
		{name: "plain make is build only", platform: "Darwin", arch: "arm64", osVersion: "26.2", sdk: "26.2", wantOutput: "go build ./..."},
		{name: "supported Mac", target: "install", platform: "Darwin", arch: "arm64", osVersion: "26.2", sdk: "26.2", wantHelper: true, wantOutput: "Installed "},
		{name: "first GOPATH entry", target: "install", platform: "Darwin", arch: "arm64", osVersion: "26.2", sdk: "26.2", wantHelper: true, useGopath: true, wantOutput: "Installed "},
		{name: "signed install uses first GOPATH entry", target: "install-signed", platform: "Darwin", arch: "arm64", osVersion: "26.2", sdk: "26.2", wantHelper: true, useGopath: true, wantOutput: "Installed "},
		{name: "old SDK", target: "install", platform: "Darwin", arch: "arm64", osVersion: "26.2", sdk: "15.3", wantOutput: "Skipped:"},
		{name: "old macOS", target: "install", platform: "Darwin", arch: "arm64", osVersion: "15.5", sdk: "26.0", wantOutput: "Skipped:"},
		{name: "Intel Mac", target: "install", platform: "Darwin", arch: "x86_64", osVersion: "26.0", sdk: "26.0", wantOutput: "Skipped:"},
		{name: "Linux without Swift", target: "install", platform: "Linux", wantOutput: "go install ./..."},
		{name: "keeps old helper on build failure", target: "install", platform: "Darwin", arch: "arm64", osVersion: "26", sdk: "26", swiftFails: true, haveOld: true, wantOutput: "Warning: helper installation failed"},
		{name: "Go install failure stops before Swift", target: "install", platform: "Darwin", arch: "arm64", osVersion: "26", sdk: "26", goFails: true, wantOutput: "Go install failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := t.TempDir()
			first := filepath.Join(t.TempDir(), "first Go directory")
			bin := filepath.Join(t.TempDir(), "Go bin with spaces")
			t.Setenv("GOBIN", bin)
			t.Setenv("ARGUS_INSTALL_BIN", "")
			if tc.useGopath {
				bin = filepath.Join(first, "bin")
				t.Setenv("GOBIN", "")
				if tc.target == "install" {
					t.Setenv("ARGUS_INSTALL_BIN", filepath.Join(t.TempDir(), "not-this-argus"))
				}
			}
			testutil.NoError(t, os.MkdirAll(bin, 0o700))
			t.Setenv("ARGUS_SKIP_SIGN", "1")
			t.Setenv("ARGUS_BUILD_CMD", "")
			t.Setenv("GOPATH", first+string(os.PathListSeparator)+t.TempDir())
			xcrunLog := filepath.Join(t.TempDir(), "xcrun.log")
			t.Setenv("FAKE_XCRUN_LOG", xcrunLog)
			t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("FAKE_OS", tc.platform)
			t.Setenv("FAKE_ARCH", tc.arch)
			t.Setenv("FAKE_VERSION", tc.osVersion)
			t.Setenv("FAKE_SDK", tc.sdk)
			if tc.goFails {
				t.Setenv("FAKE_GO_FAIL", "yes")
			}
			if tc.swiftFails {
				t.Setenv("FAKE_SWIFT_FAIL", "yes")
			}
			fake := func(name, body string) {
				t.Helper()
				testutil.NoError(t, os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\nset -eu\n"+body), 0o700)) //nolint:gosec // executable test fixture
			}
			fake("go", `case "$*" in
"install ./...")
  if [ "${FAKE_GO_FAIL:-}" = yes ]; then echo 'Go install failed' >&2; exit 1; fi
  touch "${GOBIN:-${GOPATH%%:*}/bin}/argus";;
"env GOBIN") printf '%s\n' "$GOBIN";;
"env GOPATH") printf '%s\n' "$GOPATH";;
"build ./...") :;;
build\ -o\ *) touch "$3";;
*) exit 2;;
esac`)
			fake("uname", `case "$1" in -s) echo "$FAKE_OS";; -m) echo "$FAKE_ARCH";; *) exit 2;; esac`)
			fake("sw_vers", `echo "$FAKE_VERSION"`)
			fake("xcrun", `printf '%s\n' "$3" >> "$FAKE_XCRUN_LOG"
case "$3" in
--show-sdk-version) echo "$FAKE_SDK";;
swiftc)
  for arg do out=$arg; done
  if [ "${FAKE_SWIFT_FAIL:-}" = yes ]; then printf 'partial helper' > "$out"; exit 1; fi
  printf 'new helper' > "$out";;
*) exit 2;;
esac`)
			helper := filepath.Join(bin, "argus-apple-naming")
			if tc.haveOld {
				testutil.NoError(t, os.WriteFile(helper, []byte("old helper"), 0o600))
			}
			args := []string{}
			if tc.target != "" {
				args = append(args, tc.target)
			}
			cmd := exec.Command("make", args...) //nolint:gosec // fixed test targets
			cmd.Dir = "../.."
			out, err := cmd.CombinedOutput()
			testutil.Contains(t, string(out), tc.wantOutput)
			if tc.goFails {
				testutil.True(t, err != nil)
			} else {
				testutil.NoError(t, err)
			}
			xcrunCalls, err := os.ReadFile(xcrunLog)
			switch {
			case tc.wantHelper || tc.swiftFails:
				testutil.NoError(t, err)
				testutil.Contains(t, string(xcrunCalls), "swiftc\n")
			case tc.sdk == "15.3":
				testutil.NoError(t, err)
				testutil.Equal(t, string(xcrunCalls), "--show-sdk-version\n")
			default:
				testutil.ErrorIs(t, err, os.ErrNotExist)
			}
			_, err = os.Stat(filepath.Join(bin, "argus"))
			if tc.target != "" && !tc.goFails {
				testutil.NoError(t, err)
			} else {
				testutil.ErrorIs(t, err, os.ErrNotExist)
			}
			data, err := os.ReadFile(helper)
			switch {
			case tc.wantHelper:
				testutil.NoError(t, err)
				testutil.Equal(t, string(data), "new helper")
			case tc.haveOld:
				testutil.NoError(t, err)
				testutil.Equal(t, string(data), "old helper")
			default:
				testutil.ErrorIs(t, err, os.ErrNotExist)
			}
		})
	}
}
