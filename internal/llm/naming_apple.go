package llm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	appleNamingTimeout     = 5 * time.Second
	appleNamingMaxPrompt   = 4096
	appleNamingUnavailable = 69 // EX_UNAVAILABLE, shared with the Swift helper.
)

// GenerateAppleName tries the optional on-device helper for five seconds at
// most. Only an adjacent helper is trusted; never search PATH or the worktree.
func GenerateAppleName(ctx context.Context, prompt string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", ErrUnavailable
	}
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	return runAppleNamingHelper(ctx, filepath.Join(filepath.Dir(executable), "argus-apple-naming"), prompt)
}

func runAppleNamingHelper(ctx context.Context, path, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", ErrEmptyPrompt
	}
	ctx, cancel := context.WithTimeout(ctx, appleNamingTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path) //nolint:gosec // Fixed helper path alongside the running Argus executable.
	cmd.Env = []string{}                  // The on-device model needs no inherited credentials or configuration.
	// Instructions are the first line; the rest is data. Keep task text off
	// the command line, and avoid feeding pasted logs into the small model.
	cmd.Stdin = strings.NewReader(nameSystemPrompt + "\nTask description: " + truncate(prompt, appleNamingMaxPrompt))
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrUnavailable
		}
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == appleNamingUnavailable {
			return "", fmt.Errorf("system model unavailable: %w", ErrUnavailable)
		}
		// Do not log the helper's stdout or stderr: it may contain task text.
		return "", fmt.Errorf("system naming helper failed: %w", err)
	}
	if name := normalizeAppleName(string(out)); name != "" {
		return name, nil
	}
	return "", errors.New("invalid name from Apple Intelligence")
}

// Foundation Models sometimes returns a short title rather than a slug.
// Only accept the requested two to four words with spaces or a single dash
// between them; do not turn arbitrary punctuation, lines, or prose into slugs.
var appleTitlePattern = regexp.MustCompile(`^[A-Za-z0-9]+(( +| *- *)[A-Za-z0-9]+){1,3}$`)

func normalizeAppleName(raw string) string {
	if name := sanitizeAndValidate(raw); name != "" {
		return name
	}
	title := strings.TrimSpace(raw)
	if !appleTitlePattern.MatchString(title) {
		return ""
	}
	words := strings.FieldsFunc(title, func(r rune) bool { return r == ' ' || r == '-' })
	name := strings.ToLower(strings.Join(words, "-"))
	// A terse refusal can otherwise look exactly like a short task title.
	for _, refusal := range []string{"cannot-summarize", "unable-to-summarize"} {
		if name == refusal || strings.HasPrefix(name, refusal+"-") {
			return ""
		}
	}
	return sanitizeAndValidate(name)
}
