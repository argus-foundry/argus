package config

import (
	"testing"

	"github.com/BurntSushi/toml"
)

func TestBoardSuppressStandalonePlugin(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"absent", ``, true},
		{"true", "[board]\nsuppress_standalone_plugin = true\n", true},
		{"false", "[board]\nsuppress_standalone_plugin = false\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c Config
			if _, err := toml.Decode(tc.src, &c); err != nil {
				t.Fatal(err)
			}
			if got := c.Board.SuppressStandalonePluginEnabled(); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
