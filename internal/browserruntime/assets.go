package browserruntime

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
)

// Explicit list excludes developer tests and node_modules even after npm ci.
//
//go:embed assets/cli.mjs assets/lifecycle.mjs assets/mcp.mjs assets/owner.mjs assets/policy.mjs assets/runner.mjs assets/telemetry.mjs assets/package.json assets/package-lock.json
var embeddedAssets embed.FS

// The browser package pin alone cannot identify adapter source. Including every
// embedded path and byte prevents a newer Argus binary from reusing old code.
var embeddedAssetDigest = func() string {
	digest, err := assetDigest(embeddedAssets)
	if err != nil {
		panic("invalid embedded browser runtime assets")
	}
	return digest
}()

func assetDigest(source fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		body, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(body)
		h.Write([]byte{0})
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:24], nil
}

func Materialize(dataDir string) (string, error) {
	root := CacheDir(dataDir)
	source, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		return "", err
	}
	return root, materialize(dataDir, root, source)
}
