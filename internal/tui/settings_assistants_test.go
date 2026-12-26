package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

const fakeAssistantSecret = "fake-s3cret"

func assistantsSV(t *testing.T) (*SettingsView, *db.DB) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	sv := testSettingsView(t)
	sv.setCategory(catAssistants)
	sv.setFocus(focusPane)
	d, ok := sv.database.(*db.DB)
	testutil.True(t, ok)
	return sv, d
}

func addAssistant(t *testing.T, sv *SettingsView, name, url string) {
	t.Helper()
	acctKey(sv, tcell.KeyRune, 'n')
	acctType(sv, name)
	acctKey(sv, tcell.KeyEnter, 0)
	acctType(sv, url)
	acctKey(sv, tcell.KeyEnter, 0)
}

func assistantScreen(t *testing.T, sv *SettingsView) string {
	t.Helper()
	screen := tcell.NewSimulationScreen("")
	testutil.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(140, 40)
	sv.SetRect(0, 0, 140, 40)
	sv.Draw(screen)
	screen.Show()
	cells, _, _ := screen.GetContents()
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(string(c.Runes))
	}
	return b.String()
}

func TestSettingsAssistants(t *testing.T) {
	sv, d := assistantsSV(t)
	testutil.Equal(t, sv.category.Label(), "Assistants")
	testutil.Contains(t, sv.rows[0].label, "(none)")

	addAssistant(t, sv, "lumi", "https://lumi.invalid/hook?key=urlsecret")
	cfg := d.Config().Assistants
	testutil.Equal(t, cfg.Default, "lumi")
	testutil.Equal(t, cfg.Targets["lumi"].WebhookURL, "https://lumi.invalid/hook?key=urlsecret")

	selectRow(t, sv, srAssistantField, accountKey("lumi", asstFieldSecret))
	acctKey(sv, tcell.KeyEnter, 0)
	testutil.True(t, sv.IsEditing())
	acctType(sv, fakeAssistantSecret)
	drawn := assistantScreen(t, sv)
	testutil.True(t, !strings.Contains(drawn, fakeAssistantSecret))
	testutil.True(t, !strings.Contains(drawn, "urlsecret"))
	acctKey(sv, tcell.KeyEnter, 0)
	testutil.Equal(t, d.Config().Assistants.Targets["lumi"].Secret, fakeAssistantSecret)
	drawn = assistantScreen(t, sv)
	testutil.Contains(t, drawn, maskedSecret)
	testutil.True(t, !strings.Contains(drawn, fakeAssistantSecret))

	// A blank edit keeps the secret; d on the secret row clears it.
	acctKey(sv, tcell.KeyRune, 'e')
	acctKey(sv, tcell.KeyEnter, 0)
	testutil.Equal(t, d.Config().Assistants.Targets["lumi"].Secret, fakeAssistantSecret)
	acctKey(sv, tcell.KeyRune, 'd')
	testutil.Equal(t, d.Config().Assistants.Targets["lumi"].Secret, "")

	addAssistant(t, sv, "grok", "not-a-url")
	testutil.Contains(t, sv.assistantErr, "http")
	testutil.Equal(t, d.Config().Assistants.Targets["grok"].WebhookURL, "")
	acctKey(sv, tcell.KeyRune, 'n')
	acctType(sv, "LUMI")
	acctKey(sv, tcell.KeyEnter, 0)
	testutil.Contains(t, sv.assistantErr, "already exists")

	selectRow(t, sv, srAssistantDefault, "_default")
	acctKey(sv, tcell.KeyRight, 0)
	testutil.Equal(t, d.Config().Assistants.Default, "grok")

	selectRow(t, sv, srAssistant, "grok")
	acctKey(sv, tcell.KeyRune, 'd')
	testutil.Contains(t, assistantScreen(t, sv), "Press d again")
	acctKey(sv, tcell.KeyRune, 'd')
	testutil.DeepEqual(t, d.Config().Assistants.Names(), []string{"lumi"})
	testutil.Equal(t, d.Config().Assistants.Default, "")
}

func TestSettingsAssistants_ConfigTomlAndRemoteReadOnly(t *testing.T) {
	sv := testSettingsViewWithConfigToml(t, `
[assistants]
default = "lumi"
[assistants.targets.lumi]
webhook_url = "https://lumi.invalid"
secret = "`+fakeAssistantSecret+`"
`)
	sv.setCategory(catAssistants)
	sv.setFocus(focusPane)
	testutil.Contains(t, sv.rows[0].label, "(config.toml)")
	selectRow(t, sv, srAssistantField, accountKey("lumi", asstFieldSecret))
	acctKey(sv, tcell.KeyEnter, 0)
	testutil.True(t, !sv.IsEditing())
	testutil.Contains(t, sv.assistantErr, "read-only")
	testutil.True(t, !strings.Contains(assistantScreen(t, sv), fakeAssistantSecret))

	sv.SetRemote(true)
	acctKey(sv, tcell.KeyRune, 'n')
	testutil.True(t, !sv.IsEditing())
	testutil.Contains(t, sv.assistantErr, "--remote")
}

func TestDisplaySecret_References(t *testing.T) {
	testutil.Equal(t, displaySecret("keychain://svc"), "keychain://svc")
	testutil.Equal(t, displaySecret("literal"), maskedSecret)
	testutil.True(t, config.IsSecretReference("op://v/i/f"))
}
