// Package assistant delivers task notes to external assistant webhooks.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/config"
)

const (
	// Timeout bounds one webhook request.
	Timeout = 10 * time.Second

	maxErrorBody = 300
)

// Note is the JSON body posted to a webhook.
type Note struct {
	Agent     string   `json:"agent"`
	Message   string   `json:"message"`
	Project   string   `json:"project,omitempty"`
	TaskID    string   `json:"task_id,omitempty"`
	TaskName  string   `json:"task_name,omitempty"`
	Branch    string   `json:"branch,omitempty"`
	Status    string   `json:"status,omitempty"`
	Title     string   `json:"title,omitempty"`
	Category  string   `json:"category,omitempty"`
	Links     []string `json:"links,omitempty"`
	Timestamp string   `json:"timestamp"`
}

// Send posts note to target. token is the already resolved bearer token and is
// never included in a returned error; neither is the URL's path or query.
func Send(ctx context.Context, target config.AssistantTarget, token string, note Note) (int, error) {
	if err := config.ValidateWebhookURL(target.WebhookURL); err != nil {
		return 0, err
	}
	body, err := json.Marshal(note)
	if err != nil {
		return 0, fmt.Errorf("encode note: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("could not build the webhook request")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	// Redirects are refused so the note and token only reach the configured URL.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req) //nolint:gosec // G704: the URL is the user's own configured webhook
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("webhook request to %s failed: %s", req.URL.Host, scrub(err.Error(), target.WebhookURL, token))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	// Read past the cut so a token straddling it is still scrubbed whole.
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*maxErrorBody+int64(len(token))))
	msg := fmt.Sprintf("webhook returned HTTP %d", resp.StatusCode)
	if snippet := truncate(strings.TrimSpace(scrub(string(raw), target.WebhookURL, token)), maxErrorBody); snippet != "" {
		msg += ": " + snippet
	}
	return resp.StatusCode, errors.New(msg)
}

func scrub(s, webhookURL, token string) string {
	s = strings.ReplaceAll(s, webhookURL, "[webhook]")
	if token != "" {
		s = strings.ReplaceAll(s, token, "[redacted]")
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
