package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestAssistantsResolve(t *testing.T) {
	two := map[string]AssistantTarget{
		"lumi": {WebhookURL: "https://lumi.invalid"},
		"Grok": {WebhookURL: "https://grok.invalid"},
	}
	for _, tc := range []struct {
		name, def, requested       string
		targets                    map[string]AssistantTarget
		wantName, wantAgent, inErr string
	}{
		{name: "omitted uses default", def: "lumi", targets: two, wantName: "lumi", wantAgent: "lumi"},
		{name: "named, any case", def: "lumi", requested: "gROK", targets: two, wantName: "Grok", wantAgent: "Grok"},
		{name: "default in another case", def: "LUMI", targets: two, wantName: "lumi", wantAgent: "lumi"},
		{name: "fallback keeps request", def: "lumi", requested: "hal", targets: two, wantName: "lumi", wantAgent: "hal"},
		{name: "named without default", requested: "lumi", targets: two, wantName: "lumi", wantAgent: "lumi"},
		{name: "unknown without default", requested: "hal", targets: two, inErr: "configured targets: Grok, lumi"},
		{name: "omitted without default", targets: two, inErr: "no default"},
		{name: "dangling default", def: "gone", targets: two, inErr: "no default"},
		{name: "nothing configured", def: "lumi", inErr: "no assistant webhook is configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name, agent, _, err := AssistantsConfig{Default: tc.def, Targets: tc.targets}.Resolve(tc.requested)
			if tc.inErr != "" {
				if err == nil {
					t.Fatal("expected an error")
				}
				testutil.Contains(t, err.Error(), tc.inErr)
				return
			}
			testutil.NoError(t, err)
			testutil.Equal(t, name, tc.wantName)
			testutil.Equal(t, agent, tc.wantAgent)
		})
	}
}

func TestAssistantsConfigToml(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	testutil.NoError(t, os.WriteFile(path, []byte(`
[assistants]
default = "lumi"
[assistants.targets.lumi]
webhook_url = "https://lumi.invalid/hook"
secret = "env://FAKE_LUMI_TOKEN"
`), 0o600))
	l := NewFileLoader(path)
	base := DefaultConfig()
	base.Assistants.Targets = map[string]AssistantTarget{"stored": {WebhookURL: "https://stored.invalid"}}
	got := l.Apply(base)

	testutil.Equal(t, got.Assistants.Default, "lumi")
	testutil.DeepEqual(t, got.Assistants.Names(), []string{"lumi", "stored"})
	testutil.Equal(t, got.Assistants.Targets["lumi"].Secret, "env://FAKE_LUMI_TOKEN")
	testutil.Equal(t, len(base.Assistants.Targets), 1)
	src := l.AssistantSources()
	testutil.True(t, src.Default)
	testutil.True(t, src.Targets["lumi"])
	testutil.True(t, !src.Targets["stored"])

	out, err := json.Marshal(got)
	testutil.NoError(t, err)
	for _, leak := range []string{"lumi.invalid", "FAKE_LUMI_TOKEN", "stored.invalid"} {
		if strings.Contains(string(out), leak) {
			t.Fatalf("JSON config leaks %q", leak)
		}
	}
}
