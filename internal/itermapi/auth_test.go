package itermapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

// stubOsascript replaces the osascript runner for one test, so no test ever
// runs the real osascript (TestMain arms a panicking stub by default).
func stubOsascript(t *testing.T, fn func(ctx context.Context, script string) ([]byte, error)) {
	t.Helper()
	prev := runOsascript
	runOsascript = fn
	t.Cleanup(func() { runOsascript = prev })
}

// Cookies are single-use in iTerm2, so credentials never caches: every call
// runs osascript again.
func TestCredentials_ParsesFreshEachCall(t *testing.T) {
	calls := 0
	var gotScript string
	stubOsascript(t, func(_ context.Context, script string) ([]byte, error) {
		calls++
		gotScript = script
		return fmt.Appendf(nil, "cookie%d key456\n", calls), nil
	})

	cookie, key, err := credentials(context.Background())
	testutil.NoError(t, err)
	testutil.Equal(t, cookie, "cookie1")
	testutil.Equal(t, key, "key456")
	testutil.Equal(t, gotScript, `tell application "iTerm2" to request cookie and key for app named "Argus"`)

	cookie, _, err = credentials(context.Background())
	testutil.NoError(t, err)
	testutil.Equal(t, cookie, "cookie2")
	testutil.Equal(t, calls, 2)
}

func TestCredentials_Errors(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
		err  error
	}{
		{"empty output", "", nil},
		{"one field", "onlycookie", nil},
		{"three fields", "a b c", nil},
		{"osascript failure", "", errors.New("exit status 1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stubOsascript(t, func(context.Context, string) ([]byte, error) {
				calls++
				return []byte(tc.out), tc.err
			})
			_, _, err := credentials(context.Background())
			testutil.ErrorIs(t, err, ErrAuth)
			if tc.out != "" {
				// Never echo osascript output: it may hold a cookie.
				testutil.False(t, strings.Contains(err.Error(), tc.out))
			}
			testutil.Equal(t, calls, 1)
		})
	}
}

func TestCredentials_ContextCanceled(t *testing.T) {
	stubOsascript(t, func(ctx context.Context, _ string) ([]byte, error) {
		<-ctx.Done()
		return nil, errors.New("signal: killed")
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := credentials(ctx)
	testutil.ErrorIs(t, err, context.Canceled)
}

func TestDefaultRunOsascript_Argv(t *testing.T) {
	prev := osascriptBin
	osascriptBin = "/bin/echo" // never the real osascript
	t.Cleanup(func() { osascriptBin = prev })

	out, err := defaultRunOsascript(context.Background(), "the script")
	testutil.NoError(t, err)
	testutil.Equal(t, string(out), "-e the script\n")
}

func TestDefaultSocketPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := defaultSocketPath()
	testutil.NoError(t, err)
	testutil.Equal(t, got, home+"/Library/Application Support/iTerm2/private/socket")
}

func TestDefaultSocketPath_NoHome(t *testing.T) {
	t.Setenv("HOME", "")
	_, err := defaultSocketPath()
	testutil.ErrorIs(t, err, ErrUnavailable)
}
