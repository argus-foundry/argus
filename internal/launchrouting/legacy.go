package launchrouting

// LegacyTier is an already constrained and measured backend/account tier. It
// intentionally keeps the old scalar score and fail-open semantics; modern
// policies use independent window gates instead.
type LegacyTier struct {
	Known      bool
	Uncapped   bool
	Percent    float64
	Threshold  int
	Pending    int
	Unreadable bool
}

// RankLegacy returns the candidate index, or -1 for the caller's old default
// precedence. Stable ordering breaks ties under both strategies.
func RankLegacy(tiers []LegacyTier, headroom bool) int {
	winner, bucket := -1, -1
	bestScore := 0.0
	for i, tier := range tiers {
		room := float64(tier.Threshold) - tier.Percent
		if !headroom {
			if tier.Uncapped || !tier.Known || room > 0 {
				return i
			}
			continue
		}
		rank, score := 1, -tier.Percent
		if !tier.Known {
			rank, score = 2, -float64(tier.Pending)
			if tier.Unreadable {
				rank = 0
			}
		} else if room > 0 {
			rank, score = 3, room
		}
		if rank > bucket || (rank == bucket && score > bestScore) {
			winner, bucket, bestScore = i, rank, score
		}
	}
	return winner
}
