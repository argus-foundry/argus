package transcriptstate

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestChecklistCodex(t *testing.T) {
	var plan Checklist
	plan.consume([]byte(`{"timestamp":"2026-12-03T01:00:00Z","type":"response_item","payload":{"type":"function_call","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"Read\",\"status\":\"completed\"},{\"step\":\"Build\",\"status\":\"in_progress\"},{\"step\":\"Ship\",\"status\":\"pending\"}]}"}}`), true)
	testutil.DeepEqual(t, plan.Steps, []Step{
		{Title: "Read", Status: Done}, {Title: "Build", Status: Current, Started: time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)}, {Title: "Ship", Status: Pending},
	})
	plan.consume([]byte(`{"timestamp":"2026-12-03T01:05:00Z","type":"response_item","payload":{"type":"function_call","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"Build\",\"status\":\"in_progress\"}]}"}}`), true)
	testutil.Equal(t, plan.Steps[0].Started.Minute(), 0)
	plan.consume([]byte(`{"type":"response_item","payload":{"type":"function_call","name":"update_plan","arguments":"{\"plan\":[]}"}}`), true)
	testutil.Equal(t, len(plan.Steps), 0)
}

func TestChecklistClaude(t *testing.T) {
	var plan Checklist
	for _, record := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":[{"content":"Run tests","status":"in_progress"}]}}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":[]}}]}}`,
	} {
		plan.consume([]byte(record), false)
	}
	testutil.DeepEqual(t, plan.Steps, []Step{{Title: "Run tests", Status: Current}})
	for _, record := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"create","name":"TaskCreate","input":{"subject":"Ship changes"}}]}}`,
		`{"type":"user","toolUseResult":{"task":{"id":"1","subject":"Ship changes"}},"message":{"content":[{"type":"tool_result","tool_use_id":"create"}]}}`,
		`{"type":"assistant","timestamp":"2026-12-03T01:00:00Z","message":{"content":[{"type":"tool_use","id":"start","name":"TaskUpdate","input":{"taskId":"1","status":"in_progress"}}]}}`,
		`{"type":"user","toolUseResult":{"success":true,"taskId":"1"},"message":{"content":[{"type":"tool_result","tool_use_id":"start"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"fail","name":"TaskUpdate","input":{"taskId":"1","status":"deleted"}}]}}`,
		`{"type":"user","toolUseResult":{"success":false},"message":{"content":[{"type":"tool_result","tool_use_id":"fail","is_error":true}]}}`,
	} {
		plan.consume([]byte(record), false)
	}
	testutil.DeepEqual(t, plan.Steps, []Step{{Title: "Ship changes", Status: Current, Started: time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)}})
}

func TestChecklistTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	record := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":[{"content":"Run tests","status":"pending"}]}}]}}`
	testutil.NoError(t, os.WriteFile(path, []byte(record), 0o600))
	var plan Checklist
	read := func() {
		f, err := os.Open(path)
		testutil.NoError(t, err)
		defer f.Close()
		testutil.NoError(t, plan.Read(f, false))
	}
	read()
	testutil.Equal(t, len(plan.Steps), 0)
	testutil.NoError(t, os.WriteFile(path, []byte(record+"\n"), 0o600))
	read()
	testutil.DeepEqual(t, plan.Steps, []Step{{Title: "Run tests", Status: Pending}})
	testutil.NoError(t, os.WriteFile(path, nil, 0o600))
	read()
	testutil.Equal(t, len(plan.Steps), 0)
}
