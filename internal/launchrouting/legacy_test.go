package launchrouting

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRankLegacy(t *testing.T) {
	known := func(pct float64) LegacyTier { return LegacyTier{Known: true, Percent: pct, Threshold: 80} }
	for _, tc := range []struct {
		name     string
		tiers    []LegacyTier
		headroom bool
		want     int
	}{
		{"empty", nil, false, -1},
		{"ordered skips exact threshold", []LegacyTier{known(80), {Uncapped: true}}, false, 1},
		{"ordered unread fails open", []LegacyTier{{}, known(30)}, false, 0},
		{"largest headroom", []LegacyTier{known(50), known(40), known(40)}, true, 1},
		{"known beats unread", []LegacyTier{{Uncapped: true}, known(79)}, true, 1},
		{"all capped lowest usage", []LegacyTier{known(95), known(85)}, true, 1},
		{"unread load tie order", []LegacyTier{known(85), {Pending: 2}, {Pending: 1}, {Pending: 1}}, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) { testutil.Equal(t, RankLegacy(tc.tiers, tc.headroom), tc.want) })
	}
}
