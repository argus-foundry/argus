#!/bin/sh
# Optional helper; never required by the standard Go build/install.
set -eu

supported() {
    [ "$(uname -s):$(uname -m)" = "Darwin:arm64" ] || return 1
    version=$(sw_vers -productVersion) || return 1
    [ "${version%%.*}" -ge 26 ] 2>/dev/null || return 1
    sdk=$(xcrun --sdk macosx --show-sdk-version 2>/dev/null) || return 1
    [ "${sdk%%.*}" -ge 26 ] 2>/dev/null
}

if ! supported; then
    if [ "${1:-}" = "--optional" ]; then
        if [ "$(uname -s)" = Darwin ]; then
            echo "[install-apple-naming] Skipped: requires Apple silicon, macOS 26+, and a macOS 26+ SDK"
        fi
        exit 0
    fi
    echo "Apple Intelligence naming requires Apple silicon, macOS 26+, and a macOS 26+ SDK" >&2
    exit 1
fi

if [ "${1:-}" = "--optional" ]; then
    if ! sh "$0"; then
        echo "[install-apple-naming] Warning: helper installation failed; Argus was still installed" >&2
    fi
    exit 0
fi

if [ -n "${ARGUS_INSTALL_BIN:-}" ]; then
    bin=$(dirname "$ARGUS_INSTALL_BIN")
else
    bin=$(go env GOBIN)
    if [ -z "$bin" ]; then
        gopath=$(go env GOPATH)
        bin="${gopath%%:*}/bin"
    fi
fi

source_dir=$(CDPATH= cd -P "$(dirname "$0")/../macos/AppleNaming" && pwd)
mkdir -p "$bin"
tmpdir=$(mktemp -d "$bin/.argus-apple-naming.XXXXXX")
trap 'rm -rf "$tmpdir"' EXIT
trap 'exit 1' HUP INT TERM
xcrun --sdk macosx swiftc -target arm64-apple-macosx26.0 -parse-as-library -O \
    "$source_dir/main.swift" -o "$tmpdir/argus-apple-naming"
mv -f "$tmpdir/argus-apple-naming" "$bin/argus-apple-naming"
echo "Installed $bin/argus-apple-naming"
