package agent

import (
	"os"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/transcriptstate"
)

func TestReadCodexTaskChecklist(t *testing.T) {
	fixture := newCodexMoveFixture(t)
	f, err := os.OpenFile(fixture.rollout, os.O_APPEND|os.O_WRONLY, 0)
	testutil.NoError(t, err)
	_, err = f.WriteString(`{"type":"response_item","payload":{"type":"function_call","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"Verify patch\",\"status\":\"pending\"}]}"}}` + "\n")
	testutil.NoError(t, err)
	testutil.NoError(t, f.Close())
	var checklist transcriptstate.Checklist
	testutil.NoError(t, ReadChecklist(fixture.task, fixture.d.Config(), &checklist))
	testutil.DeepEqual(t, checklist.Steps, []transcriptstate.Step{{Title: "Verify patch", Status: transcriptstate.Pending}})
	unrelated := *fixture.task
	unrelated.SessionID = "other-thread"
	testutil.NoError(t, ReadChecklist(&unrelated, fixture.d.Config(), &checklist))
	testutil.Equal(t, len(checklist.Steps), 0)
}
