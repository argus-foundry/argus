package gitutil

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// PREvidence describes an exact GitHub pull request and the checks on its head.
type PREvidence struct {
	State, HeadSHA, CIState string
	Draft                   bool
	ObservedAt              time.Time
}

// FetchPREvidence batches exact PR numbers by repository, deduplicating URL
// spellings. Results are keyed by lower-case canonical URL. A missing result
// is unavailable even when other aliases in that query succeeded.
func FetchPREvidence(ctx context.Context, urls []string) (map[string]PREvidence, error) {
	repos := make(map[string]map[string]string)
	for _, raw := range urls {
		url, err := ParsePRURL(raw)
		if err != nil {
			return nil, err
		}
		path := strings.ToLower(strings.TrimPrefix(url, "https://github.com/"))
		i := strings.LastIndex(path, "/pull/")
		repo, number := path[:i], path[i+len("/pull/"):]
		if repos[repo] == nil {
			repos[repo] = make(map[string]string)
		}
		repos[repo][number] = strings.ToLower(url)
	}
	results := make(map[string]PREvidence, len(urls))
	var errs []error
	for _, repo := range slices.Sorted(maps.Keys(repos)) {
		for numbers := range slices.Chunk(slices.Sorted(maps.Keys(repos[repo])), 25) {
			if err := ctx.Err(); err != nil {
				return results, err
			}
			started := time.Now()
			raw, _, err := runRepoQuery(ctx, prEvidenceQuery(repo, numbers), true)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", repo, err))
				continue
			}
			for _, number := range numbers {
				url := repos[repo][number]
				if evidence, ok := decodePREvidence(raw["pr"+number], url); ok {
					evidence.ObservedAt = started
					results[url] = evidence
				}
			}
		}
	}
	return results, errors.Join(errs...)
}

func prEvidenceQuery(repo string, numbers []string) string {
	owner, name, _ := splitRepo(repo)
	var b strings.Builder
	fmt.Fprintf(&b, "query { rateLimit { cost remaining } repo: repository(owner: %q, name: %q) {\n", owner, name)
	for _, number := range numbers {
		fmt.Fprintf(&b, `pr%s: pullRequest(number: %s) {
			url state isDraft headRefOid
			statusCheckRollup {
				commit { oid }
				contexts(first: 1) {
					totalCount
					checkRunCountsByState { state count }
					statusContextCountsByState { state count }
				}
			}
		}
`, number, number)
	}
	b.WriteString("} }")
	return b.String()
}

type prCheckRollup struct {
	Commit   struct{ OID string }
	Contexts struct {
		TotalCount                 *int
		CheckRunCountsByState      []prCheckCount
		StatusContextCountsByState []prCheckCount
	}
}

type prCheckCount struct {
	State string
	Count int
}

func decodePREvidence(raw json.RawMessage, url string) (PREvidence, bool) {
	var pr struct {
		URL, State, HeadRefOID string
		IsDraft                *bool
		StatusCheckRollup      json.RawMessage
	}
	if json.Unmarshal(raw, &pr) != nil || !strings.EqualFold(pr.URL, url) || pr.IsDraft == nil {
		return PREvidence{}, false
	}
	switch pr.State {
	case "OPEN", "MERGED", "CLOSED":
	default:
		return PREvidence{}, false
	}
	evidence := PREvidence{State: strings.ToLower(pr.State), Draft: *pr.IsDraft, HeadSHA: pr.HeadRefOID, CIState: "unknown"}
	if pr.HeadRefOID == "" {
		return evidence, true
	}
	if string(pr.StatusCheckRollup) == "null" {
		evidence.CIState = "none"
	} else {
		var rollup prCheckRollup
		if json.Unmarshal(pr.StatusCheckRollup, &rollup) == nil && rollup.Commit.OID == pr.HeadRefOID {
			evidence.CIState = classifyPRChecks(rollup)
		}
	}
	return evidence, true
}

func classifyPRChecks(rollup prCheckRollup) string {
	c := rollup.Contexts
	if c.TotalCount == nil || *c.TotalCount < 0 {
		return "unknown"
	}
	passing, pending, seen := 0, 0, 0
	for _, group := range [][]prCheckCount{c.CheckRunCountsByState, c.StatusContextCountsByState} {
		for _, check := range group {
			if check.Count <= 0 {
				continue
			}
			seen += check.Count
			switch check.State {
			case "FAILURE", "ERROR", "ACTION_REQUIRED", "CANCELLED", "STALE", "STARTUP_FAILURE", "TIMED_OUT":
				return "failing"
			case "EXPECTED", "IN_PROGRESS", "PENDING", "QUEUED", "REQUESTED", "WAITING":
				pending += check.Count
			case "SUCCESS", "NEUTRAL", "SKIPPED":
				passing += check.Count
			}
		}
	}
	switch {
	case seen != *c.TotalCount:
		return "unknown"
	case seen == 0:
		return "none"
	case pending > 0:
		return "pending"
	case passing == seen:
		return "passing"
	default:
		return "unknown"
	}
}
