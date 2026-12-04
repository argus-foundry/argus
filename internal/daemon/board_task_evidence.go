package daemon

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// pollBoardTaskEvidence runs on the existing PR tick after branch and manual
// discovery. All GitHub I/O happens between the snapshot and guarded writes.
func (d *Daemon) pollBoardTaskEvidence(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	prPaused := false
	if d.prDisableFlagPath != "" {
		if _, err := os.Stat(d.prDisableFlagPath); err == nil {
			prPaused = true
			uxlog.Log("[board] task PR lookup paused")
		}
	}
	items, err := d.board.ListOpenHeraBoardTasks()
	if err != nil {
		uxlog.Log("[board] task evidence list failed: %v", err)
		slog.Warn("[board] task evidence list failed", "err", err)
		return
	}

	type refresh struct {
		item   *db.HeraBoardItem
		sample db.HeraBoardTaskObservation
		prURL  string
	}
	var pending []refresh
	urls := make(map[string]struct{})
	for _, item := range items {
		task := item.Task
		old := task.Evidence
		r := refresh{item: item}
		if task.WorkLink != nil {
			r.sample, err = d.board.ReadHeraBoardTaskWork(item.RoleID, *task.WorkLink)
			if err != nil {
				uxlog.Log("[board] task work lookup failed role=%d item=%d: %v", item.RoleID, item.ID, err)
				slog.Warn("[board] task work lookup failed", "role", item.RoleID, "item", item.ID, "err", err)
				continue
			}
		}
		tracked := old.PRURL
		if task.PRURL == "" && r.sample.DerivedPRURL != "" {
			tracked = r.sample.DerivedPRURL
		}
		alreadyMerged := strings.EqualFold(tracked, old.PRURL) && old.PRAvailable && old.PRState == "merged"
		if !prPaused && tracked != "" && !alreadyMerged {
			r.prURL = tracked
			urls[strings.ToLower(tracked)] = struct{}{}
		}
		if task.WorkLink != nil || r.prURL != "" {
			pending = append(pending, r)
		}
	}

	started := time.Now()
	var results map[string]gitutil.PREvidence
	if len(urls) > 0 {
		results, err = d.prEvidenceFetch(ctx, slices.Sorted(maps.Keys(urls)))
		if err != nil {
			uxlog.Log("[board] task PR batch failed: %v", err)
			slog.Warn("[board] task PR batch failed", "err", err)
		}
	}
	if ctx.Err() != nil {
		return
	}
	changed := 0
	for _, r := range pending {
		if r.prURL != "" {
			p, ok := results[strings.ToLower(r.prURL)]
			if !ok {
				p = unavailableBoardPR(r.item.Task.Evidence, r.prURL)
				uxlog.Log("[board] task PR unavailable role=%d item=%d", r.item.RoleID, r.item.ID)
			}
			observedAt := p.ObservedAt
			if observedAt.IsZero() {
				observedAt = started
			}
			r.sample.PR = &db.HeraBoardTaskPRObservation{
				URL: r.prURL, State: p.State, Draft: p.Draft, HeadSHA: p.HeadSHA,
				CIState: p.CIState, ObservedAt: observedAt, Available: ok,
			}
		}
		if wrote, _ := d.board.UpdateHeraBoardTaskEvidence(r.item, r.sample); wrote {
			changed++
		} // DB logs the outcome and publishes after commit.
	}
	if len(items) > 0 {
		uxlog.Log("[board] task evidence poll open=%d refreshed=%d prs=%d unavailable=%d changed=%d",
			len(items), len(pending), len(urls), len(urls)-len(results), changed)
	}
}

func unavailableBoardPR(old db.HeraBoardTaskEvidence, url string) gitutil.PREvidence {
	if strings.EqualFold(old.PRURL, url) {
		return gitutil.PREvidence{State: old.PRState, Draft: old.PRDraft, HeadSHA: old.PRHeadSHA, CIState: old.CIState}
	}
	return gitutil.PREvidence{State: "unknown", CIState: "unknown"}
}
