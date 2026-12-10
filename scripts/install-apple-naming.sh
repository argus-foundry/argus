#!/bin/sh
# Optional helper; never required by the standard Go build/install.
set -eu

if [ "$(uname -s):$(uname -m)" != "Darwin:arm64" ]; then
    echo "Apple Intelligence naming requires Apple silicon and the macOS 26+ SDK" >&2
    exit 1
fi

if [ -n "${ARGUS_INSTALL_BIN:-}" ]; then
    bin=$(dirname "$ARGUS_INSTALL_BIN")
else
    bin=$(go env GOBIN)
    [ -n "$bin" ] || bin="$(go env GOPATH)/bin"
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
