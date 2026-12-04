package gitutil

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecodePREvidence(t *testing.T) {
	t.Parallel()
	const url = "https://github.com/owner/repo/pull/1"
	for _, tc := range []struct{ name, rollup, want string }{
		{"no checks", `null`, "none"},
		{"empty rollup", `{"commit":{"oid":"head"},"contexts":{"totalCount":0}}`, "none"},
		{"different head", `{"commit":{"oid":"old"},"contexts":{"totalCount":0}}`, "unknown"},
		{"passing", `{"commit":{"oid":"head"},"contexts":{"totalCount":2,"checkRunCountsByState":[{"state":"SUCCESS","count":1}],"statusContextCountsByState":[{"state":"SUCCESS","count":1}]}}`, "passing"},
		{"failure takes priority", `{"commit":{"oid":"head"},"contexts":{"totalCount":2,"checkRunCountsByState":[{"state":"QUEUED","count":1}],"statusContextCountsByState":[{"state":"FAILURE","count":1}]}}`, "failing"},
		{"pending", `{"commit":{"oid":"head"},"contexts":{"totalCount":1,"statusContextCountsByState":[{"state":"EXPECTED","count":1}]}}`, "pending"},
		{"incomplete totals", `{"commit":{"oid":"head"},"contexts":{"totalCount":2,"checkRunCountsByState":[{"state":"SUCCESS","count":1}]}}`, "unknown"},
		{"missing counts", `{"commit":{"oid":"head"},"contexts":{}}`, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"url":%q,"state":"OPEN","isDraft":true,"headRefOid":"head","statusCheckRollup":%s}`, url, tc.rollup)
			result, ok := decodePREvidence(json.RawMessage(raw), url)
			testutil.True(t, ok)
			testutil.Equal(t, result, PREvidence{State: "open", Draft: true, HeadSHA: "head", CIState: tc.want})
		})
	}
}

func TestFetchPREvidenceExactBatch(t *testing.T) {
	const prefix = "https://github.com/team/pull/pull/"
	calls := 0
	installGraphQLRunner(t, func(_ context.Context, _ string, args ...string) (string, int, error) {
		calls++
		query, err := os.ReadFile(strings.TrimPrefix(args[len(args)-1], "query=@"))
		testutil.NoError(t, err)
		testutil.Contains(t, string(query), `repository(owner: "team", name: "pull")`)
		testutil.Equal(t, strings.Count(string(query), "pullRequest(number:"), 3)
		testutil.Contains(t, string(query), "pr3: pullRequest(number: 3)")
		testutil.DeepEqual(t, args[2:4], []string{"--hostname", "github.com"})
		return `{
			"errors":[{"path":["repo","pr2","statusCheckRollup"]}],
			"data":{"repo":{
				"pr1":{"url":"https://github.com/TEAM/pull/pull/1","state":"MERGED","isDraft":false,"headRefOid":"old"},
				"pr2":{"url":"https://github.com/team/pull/pull/2","state":"OPEN","isDraft":false,"headRefOid":"head","statusCheckRollup":null},
				"pr3":{"url":"https://github.com/team/pull/pull/4","state":"OPEN","isDraft":false,"headRefOid":"other","statusCheckRollup":null}
			}}
		}
gh: Could not resolve status checks for PR 2
`, 1, errors.New("exit status 1")
	})
	got, err := FetchPREvidence(context.Background(), []string{prefix + "1", prefix + "2", prefix + "3", "https://github.com/TEAM/pull/pull/1"})
	testutil.NoError(t, err)
	testutil.Equal(t, calls, 1)
	testutil.Equal(t, len(got), 1)
	testutil.Equal(t, got[prefix+"1"].State, "merged")
}
