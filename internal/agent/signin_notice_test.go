package agent

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestSignInNoticeLine(t *testing.T) {
	for _, tc := range []struct {
		line string
		want bool
	}{
		{"⏵⏵ bypass permissions on · Not logged in · run /login", true},
		{"⏺ Login expired · Please run /login", true},
		{"⏺ Invalid API key · Please run /login", true},
		{"If it says signed out, run /login in that config dir.", false},
		{"ls /run/login", false},
		{"run /login · then come back", false},
		{"row with a `·` before `run /login` among the last 8 rows", false},
		{"`·` then `run /login`", false},
		{"Not logged in · run /login · esc to cancel", true},
		{"· " + strings.Repeat("prose that keeps going well past any status line ", 4) + "run /login", false},
	} {
		t.Run(tc.line, func(t *testing.T) { testutil.Equal(t, signInNoticeLine(tc.line), tc.want) })
	}
}

func TestHasSignInNoticeTextIsLoose(t *testing.T) {
	testutil.True(t, HasSignInNoticeText("Please run\n/login"))
	testutil.False(t, HasSignInNoticeText("all good"))
}

func TestSignInNoticeOnlyInLastRows(t *testing.T) {
	r := &ScreenRenderer{}
	defer r.Close()
	tail := []byte("Not logged in · run /login\r\n")
	for range 10 {
		tail = append(tail, []byte("working\r\n")...)
	}
	testutil.False(t, NewTailView(r, tail, 80, 24).SignInNotice())
	testutil.True(t, NewTailView(r, []byte("ok\r\n⏺ Login expired · Please run /login\r\n❯ "), 80, 24).SignInNotice())
	testutil.False(t, NewTailView(nil, tail, 80, 24).SignInNotice())
}
