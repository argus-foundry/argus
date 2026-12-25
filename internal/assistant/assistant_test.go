package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

const fakeToken = "fake-token-for-tests"

func TestSend_HeadersAndPayload(t *testing.T) {
	for _, tc := range []struct{ name, token, wantAuth string }{
		{"with secret", fakeToken, "Bearer " + fakeToken},
		{"without secret", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var method, ctype, auth string
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, ctype, auth = r.Method, r.Header.Get("Content-Type"), r.Header.Get("Authorization")
				_ = json.NewDecoder(r.Body).Decode(&body)
				w.WriteHeader(http.StatusAccepted)
			}))
			defer srv.Close()

			status, err := Send(context.Background(), config.AssistantTarget{WebhookURL: srv.URL}, tc.token,
				Note{Agent: "lumi", Message: "hi", TaskID: "t1", Links: []string{"a"}, Timestamp: "2026-01-01T00:00:00Z"})
			testutil.NoError(t, err)
			testutil.Equal(t, status, http.StatusAccepted)
			testutil.Equal(t, method, http.MethodPost)
			testutil.Equal(t, ctype, "application/json")
			testutil.Equal(t, auth, tc.wantAuth)
			testutil.DeepEqual(t, body, map[string]any{
				"agent": "lumi", "message": "hi", "task_id": "t1", "links": []any{"a"}, "timestamp": "2026-01-01T00:00:00Z",
			})
		})
	}
}

func TestSend_Errors(t *testing.T) {
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		// Pad so the echoed token straddles the snippet cut.
		_, _ = io.WriteString(w, strings.Repeat("x", maxErrorBody-5)+r.Header.Get("Authorization")) //nolint:gosec // G705: test fixture echoing a fake token
	}))
	defer echo.Close()
	redirect := httptest.NewServer(http.RedirectHandler(echo.URL, http.StatusTemporaryRedirect))
	defer redirect.Close()
	closed := httptest.NewServer(nil)
	closed.Close()

	for _, tc := range []struct {
		name, url, want string
		status          int
	}{
		{"non-2xx", echo.URL, "HTTP 500", 500},
		{"redirect refused", redirect.URL, "HTTP 307", 307},
		{"unreachable", closed.URL + "/hook?k=urlsecret", "failed", 0},
		{"no url", "", "webhook_url", 0},
		{"bad scheme", "ftp://example.invalid", "webhook_url", 0},
		{"userinfo", "https://u:p@example.invalid", "credentials", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, err := Send(context.Background(), config.AssistantTarget{WebhookURL: tc.url}, fakeToken, Note{})
			testutil.Equal(t, status, tc.status)
			if err == nil {
				t.Fatal("expected an error")
			}
			testutil.Contains(t, err.Error(), tc.want)
			for _, leak := range []string{"fake-", "urlsecret"} {
				if strings.Contains(err.Error(), leak) {
					t.Fatalf("error leaks %q: %v", leak, err)
				}
			}
		})
	}
}
