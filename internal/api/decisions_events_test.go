package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecisionEventsStream(t *testing.T) {
	s, d, c, _, _ := boardRESTFixture(t)
	session, _, err := s.decisions.mint(c.ID, true)
	testutil.NoError(t, err)
	handler := s.decisionMiddleware(authMiddleware("test-token", d, nil, s.routes()))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	const path = "/api/hera/board/decision-events"
	for _, tc := range []struct {
		name, path, token string
		status            int
	}{
		{"general stream", "/api/events/stream", session, http.StatusForbidden},
		{"missing credential", path, "", http.StatusUnauthorized},
		{"master credential", path, "test-token", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			testutil.Equal(t, rec.Code, tc.status)
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
	testutil.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+session)
	resp, err := server.Client().Do(req)
	testutil.NoError(t, err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("decision stream status = %d, want 200", resp.StatusCode)
	}
	testutil.Equal(t, resp.Header.Get("Content-Type"), "text/event-stream")
	reader := bufio.NewScanner(resp.Body)
	assertInvalidation := func() {
		t.Helper()
		event, data, err := readSSEEvent(reader)
		testutil.NoError(t, err)
		testutil.Equal(t, event, "invalidate")
		testutil.Equal(t, data, "{}")
	}
	assertInvalidation()
	s.Emit(model.Event{Type: model.EventTypeHeraBoardChanged, TaskID: "private-task", Payload: json.RawMessage(`{"secret":"private-board"}`)})
	assertInvalidation()
}

func TestDecisionStreamExpires(t *testing.T) {
	s, d, c, _, _ := boardRESTFixture(t)
	started := time.Now()
	s.decisions.now = func() time.Time { return started }
	session, expires, err := s.decisions.mint(c.ID, true)
	testutil.NoError(t, err)
	s.decisions.now = func() time.Time { return expires.Add(-time.Millisecond) }
	handler := s.decisionMiddleware(authMiddleware("test-token", d, nil, s.routes()))
	req := httptest.NewRequest(http.MethodGet, "/api/hera/board/decision-events", nil)
	req.Header.Set("Authorization", "Bearer "+session)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	testutil.Equal(t, rec.Code, http.StatusOK)
	testutil.Equal(t, rec.Body.String(), "event: invalidate\ndata: {}\n\n")
}
