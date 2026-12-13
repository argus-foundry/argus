package itermapi

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// authScript asks iTerm2 for an API cookie and key. It carries only the app
// name; iTerm2 shows its API permission prompt on first use.
const authScript = `tell application "iTerm2" to request cookie and key for app named "Argus"`

// Seams. Tests replace these so they never run osascript or read $HOME.
var (
	osascriptBin   = "/usr/bin/osascript"
	runOsascript   = defaultRunOsascript
	socketPathFunc = defaultSocketPath
)

func defaultRunOsascript(ctx context.Context, script string) ([]byte, error) {
	return exec.CommandContext(ctx, osascriptBin, "-e", script).Output()
}

// defaultSocketPath is iTerm2's private API socket.
func defaultSocketPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("itermapi: %w: no home directory", ErrUnavailable)
	}
	return filepath.Join(home, "Library", "Application Support", "iTerm2", "private", "socket"), nil
}

// authCache holds the per-process cookie and key.
var authCache struct {
	mu          sync.Mutex
	cookie, key string
}

// ResetAuth forgets the cached cookie and key so the next Dial asks iTerm2
// for fresh ones. Dial calls it itself when iTerm2 rejects the handshake.
func ResetAuth() {
	authCache.mu.Lock()
	authCache.cookie, authCache.key = "", ""
	authCache.mu.Unlock()
}

// credentials returns the cached cookie and key, requesting them through
// osascript on first use. Failures are not cached. Errors never include the
// osascript output, which may hold a cookie.
func credentials(ctx context.Context) (cookie, key string, err error) {
	authCache.mu.Lock()
	defer authCache.mu.Unlock()
	if authCache.cookie != "" {
		return authCache.cookie, authCache.key, nil
	}
	out, runErr := runOsascript(ctx, authScript)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", "", fmt.Errorf("itermapi: auth: %w", ctxErr)
	}
	if runErr != nil {
		return "", "", fmt.Errorf("itermapi: %w: osascript: %w", ErrAuth, runErr)
	}
	parts := strings.Fields(string(out))
	if len(parts) != 2 {
		return "", "", fmt.Errorf("itermapi: %w: unexpected osascript output (%d fields)", ErrAuth, len(parts))
	}
	authCache.cookie, authCache.key = parts[0], parts[1]
	return parts[0], parts[1], nil
}
