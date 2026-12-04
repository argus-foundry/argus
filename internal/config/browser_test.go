package config

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBrowserTimeout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		seconds int
		valid   bool
	}{
		{"default", 300, true}, {"minimum", 60, true}, {"maximum", 3600, true},
		{"zero", 0, false}, {"negative", -1, false}, {"short", 59, false}, {"long", 3601, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (BrowserConfig{IdleTimeoutSeconds: tc.seconds}).Validate()
			if tc.valid {
				testutil.NoError(t, err)
			} else {
				testutil.Error(t, err)
			}
		})
	}
	testutil.Equal(t, DefaultConfig().Browser.IdleTimeoutSeconds, 300)
}
