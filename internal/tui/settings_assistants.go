package tui

import (
	"fmt"
	"maps"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Editable assistant fields, also the suffix of an srAssistantField row key.
const (
	asstFieldURL    = "webhook_url"
	asstFieldSecret = "secret"

	maskedSecret = "••••••••" //nolint:gosec // G101: a display mask
)

// assistantEdit is the inline-edit state; an empty name means a new target's name is being typed.
type assistantEdit struct {
	active bool
	name   string
	field  string
	buf    string
}

func (sv *SettingsView) loadAssistants(cfg config.Config) {
	sv.assistants = cfg.Assistants
	sv.assistantSources = config.AssistantSources{}
	if d := sv.accountDB(); d != nil {
		sv.assistantSources = d.AssistantsFromConfigToml()
	}
	if _, ok := sv.assistants.Targets[sv.pendingAssistantDelete]; !ok {
		sv.pendingAssistantDelete = ""
	}
	if name := sv.asstEdit.name; sv.asstEdit.active && name != "" {
		if _, ok := sv.assistants.Targets[name]; !ok || sv.assistantSources.Targets[name] {
			sv.asstEdit = assistantEdit{}
		}
	}
}

// displaySecret never returns a literal secret; a source reference is not one.
func displaySecret(s string) string {
	switch {
	case s == "":
		return "(not set)"
	case config.IsSecretReference(s):
		return s
	}
	return maskedSecret
}

// displayWebhookURL hides the query and userinfo, which can carry tokens.
func displayWebhookURL(raw string) string {
	if raw == "" {
		return "(not set)"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "(invalid)"
	}
	u.User = nil
	if u.RawQuery != "" {
		u.RawQuery = "…"
	}
	return u.String()
}

// editText is what the inline editor shows: a literal secret stays masked while typed.
func (e assistantEdit) editText() string {
	if e.field == asstFieldSecret && e.name != "" && !config.IsSecretReference(e.buf) {
		return strings.Repeat("•", utf8.RuneCountInString(e.buf)) + "▎"
	}
	return e.buf + "▎"
}

func (sv *SettingsView) assistantRows() []settingsRow {
	def := sv.assistants.Default
	if def == "" {
		def = "(none)"
	} else if _, _, ok := sv.assistants.Lookup(def); !ok {
		def += " (missing)"
	}
	if sv.assistantSources.Default {
		def += " (config.toml)"
	}
	rows := []settingsRow{{kind: srAssistantDefault, key: "_default", label: "Default assistant: " + def}}

	for _, n := range sv.assistants.Names() {
		t := sv.assistants.Targets[n]
		marker := ""
		if sv.assistantSources.Targets[n] {
			marker = " (config.toml)"
		}
		rows = append(rows, settingsRow{kind: srAssistant, key: n, label: n + marker})
		for _, f := range []string{asstFieldURL, asstFieldSecret} {
			title, val := "Webhook URL", displayWebhookURL(t.WebhookURL)
			if f == asstFieldSecret {
				title, val = "Secret", displaySecret(t.Secret)
			}
			if sv.asstEdit.active && sv.asstEdit.name == n && sv.asstEdit.field == f {
				val = sv.asstEdit.editText()
			}
			rows = append(rows, settingsRow{kind: srAssistantField, key: accountKey(n, f), label: "    " + title + ": " + val})
		}
	}
	if sv.asstEdit.active && sv.asstEdit.name == "" {
		rows = append(rows, settingsRow{kind: srAssistantField, key: accountKey("", "name"),
			label: "New assistant name: " + sv.asstEdit.editText()})
	}
	return rows
}

func rowAssistantName(row *settingsRow) string {
	switch row.kind {
	case srAssistant:
		return row.key
	case srAssistantField:
		name, _ := splitAccountKey(row.key)
		return name
	}
	return ""
}

// assistantReadOnlyReason explains why target name can't be edited, or "".
func (sv *SettingsView) assistantReadOnlyReason(name string) string {
	switch {
	case sv.remote:
		return "read-only in --remote mode"
	case sv.accountDB() == nil:
		return "read-only"
	case sv.assistantSources.Targets[name]:
		return "defined in config.toml — read-only"
	}
	return ""
}

func (sv *SettingsView) rejectAssistant(format string, args ...any) bool {
	sv.assistantErr = fmt.Sprintf(format, args...)
	uxlog.Log("[settings] assistants: %s", sv.assistantErr)
	sv.rebuildRows()
	return true
}

func (sv *SettingsView) resetAssistantNotices() {
	sv.assistantErr = ""
	sv.pendingAssistantDelete = ""
}

func (sv *SettingsView) handleNewAssistant() bool {
	sv.resetAssistantNotices()
	if sv.remote || sv.accountDB() == nil {
		return sv.rejectAssistant("Assistants are read-only in --remote mode")
	}
	sv.asstEdit = assistantEdit{active: true}
	sv.rebuildRows()
	sv.selectAccountRow(srAssistantField, accountKey("", "name"))
	return true
}

func (sv *SettingsView) handleEditAssistantField() bool {
	if sv.currentRowKind() != srAssistantField {
		return false
	}
	name, field := splitAccountKey(sv.SelectedRow().key)
	if name == "" {
		return false
	}
	sv.resetAssistantNotices()
	if reason := sv.assistantReadOnlyReason(name); reason != "" {
		return sv.rejectAssistant("%s: %s", name, reason)
	}
	sv.startAssistantEdit(name, field)
	return true
}

// startAssistantEdit prefills the URL only; a secret is always retyped.
func (sv *SettingsView) startAssistantEdit(name, field string) {
	sv.asstEdit = assistantEdit{active: true, name: name, field: field}
	if field == asstFieldURL {
		sv.asstEdit.buf = sv.assistants.Targets[name].WebhookURL
	}
	sv.rebuildRows()
}

func (sv *SettingsView) commitAssistantEdit() bool {
	e := sv.asstEdit
	sv.asstEdit = assistantEdit{}
	val := strings.TrimSpace(e.buf)
	if val == "" { // blank cancels; `d` clears a secret
		sv.rebuildRows()
		return true
	}
	if e.name == "" {
		return sv.commitNewAssistant(val)
	}
	t, ok := sv.assistants.Targets[e.name]
	if !ok {
		return sv.rejectAssistant("Assistant %s no longer exists", e.name)
	}
	switch e.field {
	case asstFieldURL:
		if err := config.ValidateWebhookURL(val); err != nil {
			return sv.rejectAssistant("Rejected webhook URL for %s: %v", e.name, err)
		}
		t.WebhookURL = val
	case asstFieldSecret:
		t.Secret = val
	}
	return sv.saveAssistant(e.name, t)
}

func (sv *SettingsView) commitNewAssistant(name string) bool {
	if err := config.ValidateAssistantName(name); err != nil {
		return sv.rejectAssistant("Rejected %q: %v", name, err)
	}
	if existing, _, ok := sv.assistants.Lookup(name); ok {
		return sv.rejectAssistant("Rejected %q: assistant %q already exists", name, existing)
	}
	sv.saveAssistant(name, config.AssistantTarget{})
	if sv.assistantErr != "" {
		return true
	}
	if sv.assistants.Default == "" && !sv.assistantSources.Default {
		sv.setDefaultAssistant(name)
	}
	sv.startAssistantEdit(name, asstFieldURL)
	sv.selectAccountRow(srAssistantField, accountKey(name, asstFieldURL))
	return true
}

func (sv *SettingsView) saveAssistant(name string, t config.AssistantTarget) bool {
	d := sv.accountDB()
	if d == nil || d.AssistantsFromConfigToml().Targets[name] {
		return sv.rejectAssistant("%s is read-only", name)
	}
	if err := d.SetAssistantTarget(name, t); err != nil {
		return sv.rejectAssistant("Failed to save %s: %v", name, err)
	}
	uxlog.Log("[settings] assistants: saved %s", name)
	next := maps.Clone(sv.assistants.Targets)
	if next == nil {
		next = map[string]config.AssistantTarget{}
	}
	next[name] = t
	sv.assistants.Targets = next
	sv.rebuildRows()
	return true
}

func (sv *SettingsView) setDefaultAssistant(name string) bool {
	if sv.assistantSources.Default {
		return sv.rejectAssistant("default is defined in config.toml — read-only")
	}
	d := sv.accountDB()
	if sv.remote || d == nil {
		return sv.rejectAssistant("Assistants are read-only in --remote mode")
	}
	if err := d.SetDefaultAssistant(name); err != nil {
		return sv.rejectAssistant("Failed to save default assistant: %v", err)
	}
	uxlog.Log("[settings] assistants: default set to %q", name)
	sv.assistants.Default = name
	sv.rebuildRows()
	return true
}

func (sv *SettingsView) cycleDefaultAssistant() bool {
	sv.resetAssistantNotices()
	names := sv.assistants.Names()
	if len(names) == 0 {
		return false
	}
	return sv.setDefaultAssistant(nextAccountOption(names, sv.assistants.Default, false))
}

// handleDeleteAssistantRow handles `d`: the default row clears the default, a
// secret row clears the secret, other target rows delete the target (two presses).
func (sv *SettingsView) handleDeleteAssistantRow() bool {
	row := sv.SelectedRow()
	if row == nil {
		return false
	}
	sv.assistantErr = ""
	if row.kind == srAssistantDefault {
		return sv.setDefaultAssistant("")
	}
	name := rowAssistantName(row)
	if name == "" {
		return false
	}
	if reason := sv.assistantReadOnlyReason(name); reason != "" {
		return sv.rejectAssistant("%s: %s", name, reason)
	}
	if _, field := splitAccountKey(row.key); row.kind == srAssistantField && field == asstFieldSecret {
		t := sv.assistants.Targets[name]
		t.Secret = ""
		return sv.saveAssistant(name, t)
	}
	if sv.pendingAssistantDelete != name {
		sv.pendingAssistantDelete = name
		sv.rebuildRows()
		return true
	}
	sv.pendingAssistantDelete = ""
	if err := sv.accountDB().DeleteAssistantTarget(name); err != nil {
		return sv.rejectAssistant("Failed to delete %s: %v", name, err)
	}
	uxlog.Log("[settings] assistants: deleted %s", name)
	next := maps.Clone(sv.assistants.Targets)
	delete(next, name)
	sv.assistants.Targets = next
	if sv.assistants.Default == name && !sv.assistantSources.Default {
		sv.setDefaultAssistant("")
	}
	sv.rebuildRows()
	return true
}

func (sv *SettingsView) handleAssistantEditKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEnter:
		return sv.commitAssistantEdit()
	case tcell.KeyEscape:
		sv.asstEdit = assistantEdit{}
	case tcell.KeyDown, tcell.KeyUp, tcell.KeyLeft, tcell.KeyRight:
		return true
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(sv.asstEdit.buf) > 0 {
			_, size := utf8.DecodeLastRuneInString(sv.asstEdit.buf)
			sv.asstEdit.buf = sv.asstEdit.buf[:len(sv.asstEdit.buf)-size]
		}
	case tcell.KeyCtrlU:
		sv.asstEdit.buf = ""
	case tcell.KeyRune:
		sv.asstEdit.buf += string(ev.Rune())
	default:
		return false
	}
	sv.rebuildRows()
	return true
}

func (sv *SettingsView) pasteAssistantText(text string) {
	sv.asstEdit.buf += strings.Join(strings.Fields(text), "")
	sv.rebuildRows()
}

func (sv *SettingsView) renderAssistantsDetail(screen tcell.Screen, x, y, w, h int, row *settingsRow) {
	r := 0
	line := func(text string, style tcell.Style) {
		if r < h-1 {
			widget.DrawText(screen, x, y+r, w, text, style)
		}
		r++
	}
	name := rowAssistantName(row)
	switch {
	case row.kind == srAssistantDefault:
		line("Default assistant", theme.StyleTitle)
		line("assistant_note_send uses it when no agent is named, and forwards", theme.StyleDimmed)
		line("names without their own target to it.", theme.StyleDimmed)
	case name == "":
		line("New assistant", theme.StyleTitle)
		line("Letters, digits, - and _ (for example lumi).", theme.StyleDimmed)
	default:
		t := sv.assistants.Targets[name]
		line("Assistant "+name, theme.StyleTitle)
		if reason := sv.assistantReadOnlyReason(name); reason != "" {
			line("("+reason+")", theme.StyleDimmed)
		}
		line("  Webhook URL: "+displayWebhookURL(t.WebhookURL), theme.StyleDimmed)
		line("  Secret:      "+displaySecret(t.Secret), theme.StyleDimmed)
		r++
		line("Secret is sent as a bearer token. A keychain://, op:// or env://", theme.StyleDimmed)
		line("reference keeps the value itself out of Argus's database.", theme.StyleDimmed)
		if sv.pendingAssistantDelete == name {
			line("Delete "+name+"? Press d again to confirm.", tcell.StyleDefault.Foreground(theme.ColorError))
		}
	}
	if sv.assistantErr != "" {
		r++
		line(sv.assistantErr, tcell.StyleDefault.Foreground(theme.ColorError))
	}
	hint := "[n] add  [e] edit  [d] delete/clear  [→/enter] cycle default  [◀] rail"
	if sv.asstEdit.active {
		hint = "[enter] save  [esc] cancel  [ctrl+u] erase"
	}
	if h > 1 {
		widget.DrawText(screen, x, y+h-1, w, hint, theme.StyleDimmed)
	}
}
