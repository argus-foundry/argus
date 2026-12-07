package config

import (
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardHint(t *testing.T) {
	for _, tc := range []struct {
		name, toml  string
		on          bool
		turns, away int
	}{
		{"defaults", "", true, 3, 5},
		{"set", "[board.hint]\nturns = 1\naway_minutes = 0\n", true, 1, 0},
		{"out of range falls back", "[board.hint]\nturns = 0\naway_minutes = -1\n", true, 3, 5},
		{"too large falls back", "[board.hint]\nturns = 1000000\naway_minutes = 1000000\n", true, 3, 5},
		{"off", "[board.hint]\nenabled = false\n", false, 3, 5},
		{"no board, no hint", "[board]\nenabled = false\n[board.hint]\nenabled = true\n", false, 3, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			_, err := toml.Decode(tc.toml, &cfg)
			testutil.NoError(t, err)
			testutil.Equal(t, cfg.Board.HintEnabled(), tc.on)
			turns, away := cfg.Board.HintThresholds()
			testutil.Equal(t, turns, tc.turns)
			testutil.Equal(t, away, tc.away)
		})
	}
}
