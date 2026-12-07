package config

import (
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestChromeConfig(t *testing.T) {
	for _, tc := range []struct {
		name, src       string
		redirect, allow bool
	}{
		{"absent", ``, true, false},
		{"off", "[chrome]\nredirect = false\n", false, false},
		{"on", "[chrome]\nredirect = true\n", true, false},
		{"granted", "[chrome]\nallow_tasks = [\"42\"]\n", true, true},
		{"other task", "[chrome]\nallow_tasks = [\"421\"]\n", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c Config
			_, err := toml.Decode(tc.src, &c)
			testutil.NoError(t, err)
			testutil.Equal(t, c.Chrome.RedirectEnabled(), tc.redirect)
			testutil.Equal(t, c.Chrome.Allows("42"), tc.allow)
			testutil.False(t, c.Chrome.Allows(""))
		})
	}
}
