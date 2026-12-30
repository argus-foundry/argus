package db

import (
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestAssistantPersistence(t *testing.T) {
	d, err := OpenInMemory()
	testutil.NoError(t, err)
	defer func() { _ = d.Close() }()

	want := config.AssistantTarget{WebhookURL: "https://lumi.invalid", Secret: "fake"}
	testutil.NoError(t, d.SetAssistantTarget("lumi", want))
	testutil.NoError(t, d.SetAssistantTarget("grok", config.AssistantTarget{WebhookURL: "https://grok.invalid"}))
	testutil.NoError(t, d.SetDefaultAssistant("lumi"))
	got := d.Config().Assistants
	testutil.Equal(t, got.Default, "lumi")
	testutil.Equal(t, got.Targets["lumi"], want)

	testutil.NoError(t, d.DeleteAssistantTarget("grok"))
	testutil.DeepEqual(t, d.Config().Assistants.Names(), []string{"lumi"})

	testutil.NoError(t, d.SetConfigValue(configKeyAssistantTargets, "{broken"))
	testutil.Equal(t, len(d.Config().Assistants.Targets), 0)
	if d.SetAssistantTarget("x", want) == nil {
		t.Fatal("expected an error rather than overwriting unreadable targets")
	}
}
