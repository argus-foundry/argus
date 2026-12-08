package keymap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

func ev(k tcell.Key, r rune, m tcell.ModMask) *tcell.EventKey {
	return tcell.NewEventKey(k, r, m)
}

func TestBoardDecideBinding(t *testing.T) {
	act, ok := DefaultKeymap().Resolve(CtxHeraBoard, ev(tcell.KeyRune, 'o', 0))
	testutil.Equal(t, ok, true)
	testutil.Equal(t, act, ActBoardDecide)
	keys, warnings := Build(config.Keybindings{HeraBoard: map[string]string{"decide": "v"}})
	testutil.Equal(t, len(warnings), 0)
	act, ok = keys.Resolve(CtxHeraBoard, ev(tcell.KeyRune, 'v', 0))
	testutil.Equal(t, ok, true)
	testutil.Equal(t, act, ActBoardDecide)
	_, ok = keys.Resolve(CtxHeraBoard, ev(tcell.KeyRune, 'o', 0))
	testutil.Equal(t, ok, false)
}

// TestDefaultsParse + completeness: every default parses, is allowed in its
// context, and is unique within the context.
func TestDefaultsParseAndUnique(t *testing.T) {
	for _, ctx := range AllContexts {
		seen := map[Binding]Action{}
		for act, spec := range defaultSpecs[ctx] {
			b, err := Parse(spec)
			if err != nil {
				t.Fatalf("%s/%s default %q: %v", ctx, act, spec, err)
			}
			if msg, ok := bindingAllowed(ctx, act, b); !ok {
				t.Fatalf("%s/%s default %q not allowed: %s", ctx, act, spec, msg)
			}
			if other, dup := seen[b]; dup {
				t.Fatalf("%s: default %q binds %s and %s to the same key", ctx, spec, act, other)
			}
			seen[b] = act
		}
	}
}

// Every action present in contextOrder must have a default + a label, and vice
// versa every default must appear in contextOrder (so help renders it).
func TestInventoryConsistency(t *testing.T) {
	for _, ctx := range AllContexts {
		inOrder := map[Action]bool{}
		for _, act := range contextOrder[ctx] {
			inOrder[act] = true
			if _, ok := defaultSpecs[ctx][act]; !ok {
				t.Errorf("%s: contextOrder lists %s with no default", ctx, act)
			}
			if _, ok := actionLabels[act]; !ok {
				t.Errorf("%s: %s has no label", ctx, act)
			}
		}
		for act := range defaultSpecs[ctx] {
			if !inOrder[act] {
				t.Errorf("%s: default %s missing from contextOrder (won't show in help)", ctx, act)
			}
		}
	}
}

func TestResolve_Defaults(t *testing.T) {
	km := DefaultKeymap()
	tests := []struct {
		ctx  Context
		ev   *tcell.EventKey
		want Action
	}{
		{CtxGlobal, ev(tcell.KeyRune, 'q', 0), ActGlobalQuit},
		{CtxGlobal, ev(tcell.KeyRune, '?', 0), ActGlobalHelp},
		{CtxGlobal, ev(tcell.KeyCtrlF, 0, 0), ActGlobalFork},
		{CtxGlobal, ev(tcell.KeyCtrlK, 0, 0), ActGlobalPalette},
		{CtxGlobal, ev(tcell.KeyCtrlG, 0, 0), ActGlobalJumpNeedsInput},
		{CtxGlobal, ev(tcell.KeyCtrlB, 0, 0), ActGlobalRestoreRail},
		{CtxGlobal, ev(tcell.KeyCtrlJ, 0, 0), ActGlobalSwitcher},
		{CtxTaskList, ev(tcell.KeyRune, 'n', 0), ActTaskNew},
		{CtxTaskList, ev(tcell.KeyRune, 'S', 0), ActTaskStatusRev},
		{CtxAgent, ev(tcell.KeyCtrlL, 0, 0), ActAgentLinks},
		{CtxAgent, ev(tcell.KeyCtrlT, 0, 0), ActAgentArtifacts},
		{CtxTaskList, ev(tcell.KeyRune, 'v', 0), ActTaskArtifacts},
		{CtxAgent, ev(tcell.KeyCtrlZ, 0, 0), ActAgentZoom},
		{CtxAgent, ev(tcell.KeyUp, 0, tcell.ModCtrl|tcell.ModAlt), ActAgentTaskPrev},
		{CtxAgent, ev(tcell.KeyLeft, 0, tcell.ModCtrl|tcell.ModAlt), ActAgentPaneLeft},
		{CtxAgent, ev(tcell.KeyDown, 0, tcell.ModShift), ActAgentScrollDown},
		{CtxHeraRail, ev(tcell.KeyRune, 'w', 0), ActHeraSpawn},
		{CtxHeraRail, ev(tcell.KeyCtrlD, 0, 0), ActHeraDelete},
		{CtxHeraRail, ev(tcell.KeyRune, 'm', 0), ActHeraKanbanAdv},
		{CtxHeraRail, ev(tcell.KeyRune, 'M', 0), ActHeraKanbanRev},
		{CtxDiff, ev(tcell.KeyRune, 's', 0), ActDiffSplit},
		{CtxDiff, ev(tcell.KeyRune, 'f', 0), ActDiffFinder},
		{CtxDiff, ev(tcell.KeyRune, 'o', 0), ActDiffOpen},
		{CtxDiff, ev(tcell.KeyRune, 'e', 0), ActDiffEditor},
		{CtxDiff, ev(tcell.KeyRune, 't', 0), ActDiffTerminal},
	}
	for _, tt := range tests {
		t.Run(string(tt.want), func(t *testing.T) {
			got, ok := km.Resolve(tt.ctx, tt.ev)
			testutil.True(t, ok)
			testutil.Equal(t, got, tt.want)
		})
	}
}

func TestResolve_LooseArrowVsPlain(t *testing.T) {
	km := DefaultKeymap()
	// A plain Up (no modifier) must NOT resolve to the cmd+up action.
	_, ok := km.Resolve(CtxAgent, ev(tcell.KeyUp, 0, 0))
	testutil.False(t, ok)
	// cmd+up (mod-7) resolves; shift+up resolves to a different action.
	prev, ok := km.Resolve(CtxAgent, ev(tcell.KeyUp, 0, tcell.ModCtrl|tcell.ModAlt))
	testutil.True(t, ok)
	testutil.Equal(t, prev, ActAgentTaskPrev)
	scroll, ok := km.Resolve(CtxAgent, ev(tcell.KeyUp, 0, tcell.ModShift))
	testutil.True(t, ok)
	testutil.Equal(t, scroll, ActAgentScrollUp)
}

func TestResolve_Unbound(t *testing.T) {
	km := DefaultKeymap()
	_, ok := km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'z', 0))
	testutil.False(t, ok)
}

func TestTasksExpandAllRebind(t *testing.T) {
	km := DefaultKeymap()
	act, ok := km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'F', 0))
	testutil.Equal(t, ok, true)
	testutil.Equal(t, act, ActTaskExpandAll)
	km, warnings := Build(config.Keybindings{TaskList: map[string]string{"expand_all": "x"}})
	testutil.Equal(t, len(warnings), 0)
	act, ok = km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'x', 0))
	testutil.Equal(t, ok, true)
	testutil.Equal(t, act, ActTaskExpandAll)
	_, ok = km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'F', 0))
	testutil.Equal(t, ok, false)
}

func TestBuild_OverrideApplied(t *testing.T) {
	kb := config.Keybindings{TaskList: map[string]string{"new": "x"}}
	km, warns := Build(kb)
	testutil.Equal(t, len(warns), 0)
	// New key fires.
	got, ok := km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'x', 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActTaskNew)
	// Old key no longer maps to new-task.
	_, ok = km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'n', 0))
	testutil.False(t, ok)
}

func TestBuild_InvalidKeyspecKeepsDefault(t *testing.T) {
	kb := config.Keybindings{TaskList: map[string]string{"new": "ctrl+/"}}
	km, warns := Build(kb)
	testutil.Equal(t, len(warns), 1)
	testutil.Contains(t, warns[0].Message, "invalid keyspec")
	got, ok := km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'n', 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActTaskNew)
}

func TestBuild_AgentBareRuneRejected(t *testing.T) {
	kb := config.Keybindings{Agent: map[string]string{"links": "z"}}
	km, warns := Build(kb)
	testutil.Equal(t, len(warns), 1)
	testutil.Contains(t, warns[0].Message, "modifier")
	// Default ctrl+l survives; bare z does nothing in agent ctx.
	got, ok := km.Resolve(CtxAgent, ev(tcell.KeyCtrlL, 0, 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActAgentLinks)
	_, ok = km.Resolve(CtxAgent, ev(tcell.KeyRune, 'z', 0))
	testutil.False(t, ok)
}

func TestBuild_StructuralKeyRejected(t *testing.T) {
	for _, spec := range []string{"enter", "esc", "tab", "backtab"} {
		kb := config.Keybindings{TaskList: map[string]string{"new": spec}}
		_, warns := Build(kb)
		if len(warns) != 1 {
			t.Fatalf("spec %q: want 1 warning, got %d", spec, len(warns))
		}
		testutil.Contains(t, warns[0].Message, "reserved")
	}
}

func TestBuild_PlainNavKeyRejected(t *testing.T) {
	// Plain arrows AND plain page/home/end keys are reserved everywhere, because
	// the fast-path lookup strips modifiers (a plain binding would also capture
	// the cmd/shift variant).
	for _, spec := range []string{"up", "down", "pgdn", "pgup", "home", "end"} {
		kb := config.Keybindings{Global: map[string]string{"tab_tasks": spec}}
		_, warns := Build(kb)
		if len(warns) != 1 {
			t.Fatalf("spec %q: want 1 warning, got %d", spec, len(warns))
		}
		testutil.Contains(t, warns[0].Message, "navigation key")
	}
}

func TestBuild_ReservedContextKeyRejected(t *testing.T) {
	// `q` is structural (exit) in the diff view; `h`/`l` are structural focus in
	// settings. Binding an action onto them would be silently shadowed, so reject.
	cases := []struct {
		kb   config.Keybindings
		ctx  Context
		dflt Binding
	}{
		{config.Keybindings{Diff: map[string]string{"split": "q"}}, CtxDiff, Binding{Key: tcell.KeyRune, Rune: 's'}},
		{config.Keybindings{Settings: map[string]string{"edit": "h"}}, CtxSettings, Binding{Key: tcell.KeyRune, Rune: 'e'}},
		{config.Keybindings{Settings: map[string]string{"edit": "l"}}, CtxSettings, Binding{Key: tcell.KeyRune, Rune: 'e'}},
	}
	for _, c := range cases {
		km, warns := Build(c.kb)
		testutil.Equal(t, len(warns), 1)
		testutil.Contains(t, warns[0].Message, "reserved as structural")
		// Default survived.
		if c.ctx == CtxDiff {
			got, _ := km.Resolve(CtxDiff, ev(tcell.KeyRune, 's', 0))
			testutil.Equal(t, got, ActDiffSplit)
		} else {
			got, _ := km.Resolve(CtxSettings, ev(tcell.KeyRune, 'e', 0))
			testutil.Equal(t, got, ActSettingsEdit)
		}
	}
}

func TestBuild_CtrlLetterOverrideHonored(t *testing.T) {
	// A ctrl-letter override in a rune-default context must resolve (the dispatch
	// sites now resolve for all key types, not just runes).
	km, warns := Build(config.Keybindings{TaskList: map[string]string{"new": "ctrl+n"}})
	testutil.Equal(t, len(warns), 0)
	got, ok := km.Resolve(CtxTaskList, ev(tcell.KeyCtrlN, 0, 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActTaskNew)
}

func TestBuild_ConflictKeepsDefault(t *testing.T) {
	// Rebind copy onto 'n', which is already new-task's key.
	kb := config.Keybindings{TaskList: map[string]string{"copy": "n"}}
	km, warns := Build(kb)
	testutil.Equal(t, len(warns), 1)
	testutil.Contains(t, warns[0].Message, "conflicts")
	// new-task keeps 'n'; copy keeps its default 'c'.
	got, _ := km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'n', 0))
	testutil.Equal(t, got, ActTaskNew)
	got, _ = km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'c', 0))
	testutil.Equal(t, got, ActTaskCopy)
}

func TestBuild_UnknownActionIgnored(t *testing.T) {
	kb := config.Keybindings{TaskList: map[string]string{"bogus": "x"}}
	_, warns := Build(kb)
	testutil.Equal(t, len(warns), 0)
}

func TestBuild_RetiredBoardDoneIgnored(t *testing.T) {
	for _, spec := range []string{"d", "x", "not a keyspec"} {
		t.Run(spec, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			testutil.NoError(t, os.WriteFile(path, []byte("[keybindings.hera_board]\ndone = '"+spec+"'\n"), 0600))
			loader := config.NewFileLoader(path)
			cfg := loader.Apply(config.DefaultConfig())
			testutil.NoError(t, loader.Err())
			km, warnings := Build(cfg.Keybindings)
			testutil.Equal(t, len(warnings), 0)
			act, ok := km.Resolve(CtxHeraBoard, ev(tcell.KeyRune, 'x', 0))
			testutil.True(t, ok)
			testutil.Equal(t, act, ActBoardDismiss)
			act, ok = km.Resolve(CtxHeraBoard, ev(tcell.KeyRune, 'd', 0))
			testutil.True(t, ok)
			testutil.Equal(t, act, ActBoardDefer)
			act, ok = km.Resolve(CtxHeraBoard, ev(tcell.KeyRune, 'D', 0))
			testutil.True(t, ok)
			testutil.Equal(t, act, ActBoardShowDeferred)
			_, ok = km.BindingFor(CtxHeraBoard, Action("hera_board.done"))
			testutil.False(t, ok)
		})
	}
}

func TestBuild_EmptySpecIgnored(t *testing.T) {
	kb := config.Keybindings{TaskList: map[string]string{"new": "   "}}
	km, warns := Build(kb)
	testutil.Equal(t, len(warns), 0)
	got, _ := km.Resolve(CtxTaskList, ev(tcell.KeyRune, 'n', 0))
	testutil.Equal(t, got, ActTaskNew)
}

func TestWarning_String(t *testing.T) {
	w := Warning{Context: CtxTaskList, Action: ActTaskNew, Message: "boom"}
	testutil.True(t, strings.Contains(w.String(), "tasklist.new"))
}

func TestKeymap_ActionLabel(t *testing.T) {
	km := DefaultKeymap()
	testutil.Equal(t, km.ActionLabel(ActTaskNew), "new task")
	// Unknown action falls back to its id.
	testutil.Equal(t, km.ActionLabel(Action("nope.x")), "nope.x")
}

func TestKeymap_Bindings(t *testing.T) {
	km := DefaultKeymap()
	b := km.Bindings(CtxTaskList)
	got, ok := b[ActTaskNew]
	testutil.True(t, ok)
	testutil.Equal(t, got, Binding{Key: tcell.KeyRune, Rune: 'n'})
}

func TestKeymap_HelpRows(t *testing.T) {
	km := DefaultKeymap()
	rows := km.HelpRows(CtxTaskList)
	testutil.True(t, len(rows) > 0)
	// First row follows contextOrder (ActTaskNew) and carries key + label.
	testutil.Equal(t, rows[0].Key, "n")
	testutil.Equal(t, rows[0].Label, "new task")
	// An override is reflected in the rows.
	km2, _ := Build(config.Keybindings{TaskList: map[string]string{"new": "x"}})
	testutil.Equal(t, km2.HelpRows(CtxTaskList)[0].Key, "x")
}

func TestOverridesFor_AllContexts(t *testing.T) {
	kb := config.Keybindings{
		Global:    map[string]string{"quit": "Q"},
		TaskList:  map[string]string{"new": "x"},
		Agent:     map[string]string{"zoom": "ctrl+w"},
		FilePanel: map[string]string{"open": "O"},
		Diff:      map[string]string{"split": "u"},
		Settings:  map[string]string{"edit": "E"},
		HeraRail:  map[string]string{"spawn_worker": "W"},
		HeraBoard: map[string]string{"toggle": "b"},
	}
	for _, ctx := range AllContexts {
		testutil.NotNil(t, overridesFor(kb, ctx))
	}
	testutil.Nil(t, overridesFor(kb, Context("bogus")))
}

func TestBinding_StringFallback(t *testing.T) {
	// A named special key (no ctrl-letter, no rune) renders its name; an unknown
	// key falls back to key(N).
	testutil.Equal(t, (Binding{Key: tcell.KeyHome}).String(), "home")
	testutil.Contains(t, (Binding{Key: tcell.KeyF5}).String(), "key(")
}

// TestGlobalSwitcher_ReplacesAgentSwitcher pins add-two-column-switcher's
// keymap rename: ctrl+j is the GLOBAL jump switcher, the agent-context
// agent.switcher action is gone (its old override no longer applies), and a
// global.switcher override moves the key.
func TestGlobalSwitcher_ReplacesAgentSwitcher(t *testing.T) {
	t.Run("ctrl+j no longer resolves in the agent context", func(t *testing.T) {
		_, ok := DefaultKeymap().Resolve(CtxAgent, ev(tcell.KeyCtrlJ, 0, 0))
		testutil.False(t, ok)
	})

	t.Run("an old agent.switcher override is ignored", func(t *testing.T) {
		km, warns := Build(config.Keybindings{Agent: map[string]string{"switcher": "ctrl+e"}})
		testutil.Equal(t, len(warns), 0)
		_, ok := km.Resolve(CtxAgent, ev(tcell.KeyCtrlE, 0, 0))
		testutil.False(t, ok)
		got, ok := km.Resolve(CtxGlobal, ev(tcell.KeyCtrlJ, 0, 0))
		testutil.True(t, ok)
		testutil.Equal(t, got, ActGlobalSwitcher)
	})

	t.Run("global.switcher override moves the key", func(t *testing.T) {
		km, warns := Build(config.Keybindings{Global: map[string]string{"switcher": "ctrl+e"}})
		testutil.Equal(t, len(warns), 0)
		got, ok := km.Resolve(CtxGlobal, ev(tcell.KeyCtrlE, 0, 0))
		testutil.True(t, ok)
		testutil.Equal(t, got, ActGlobalSwitcher)
		_, ok = km.Resolve(CtxGlobal, ev(tcell.KeyCtrlJ, 0, 0))
		testutil.False(t, ok)
	})

	t.Run("labelled and listed in the Global help rows", func(t *testing.T) {
		testutil.Equal(t, DefaultKeymap().ActionLabel(ActGlobalSwitcher), "jump switcher (tasks + projects)")
		found := false
		for _, r := range DefaultKeymap().HelpRows(CtxGlobal) {
			if r.Label == "jump switcher (tasks + projects)" {
				found = true
				testutil.Equal(t, r.Key, "ctrl+j")
			}
		}
		testutil.True(t, found)
	})
}

// TestResidentActions covers keybindings delta: global.resident (ctrl+\) and
// global.tab_resident (0) are CtxGlobal defaults, listed in help order, with
// labels, and conflict-free.
func TestResidentActions(t *testing.T) {
	testutil.Equal(t, string(ActGlobalResident), "global.resident")
	testutil.Equal(t, string(ActGlobalTabResident), "global.tab_resident")

	km, warns := Build(config.Keybindings{})
	testutil.Equal(t, len(warns), 0)

	got, ok := km.Resolve(CtxGlobal, ev(tcell.KeyCtrlBackslash, 0, 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActGlobalResident)
	got, ok = km.Resolve(CtxGlobal, ev(tcell.KeyRune, '0', 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActGlobalTabResident)

	rb, ok := km.BindingFor(CtxGlobal, ActGlobalResident)
	testutil.True(t, ok)
	testutil.Equal(t, rb.String(), `ctrl+\`)
	tb, ok := km.BindingFor(CtxGlobal, ActGlobalTabResident)
	testutil.True(t, ok)
	testutil.Equal(t, tb.String(), "0")
	testutil.NotEqual(t, km.ActionLabel(ActGlobalResident), string(ActGlobalResident))
	testutil.NotEqual(t, km.ActionLabel(ActGlobalTabResident), string(ActGlobalTabResident))

	var inOrder int
	for _, a := range ContextOrder(CtxGlobal) {
		if a == ActGlobalResident || a == ActGlobalTabResident {
			inOrder++
		}
	}
	testutil.Equal(t, inOrder, 2)

	// No other global default shares either binding.
	for act, spec := range defaultSpecs[CtxGlobal] {
		if act == ActGlobalResident || act == ActGlobalTabResident {
			continue
		}
		testutil.NotEqual(t, spec, `ctrl+\`)
		testutil.NotEqual(t, spec, "0")
	}
}

// resize-without-restart: the on-demand re-render chord is a plain ctrl+letter
// so every terminal delivers it with no setup.
func TestAgentRerender_DefaultCtrlN(t *testing.T) {
	km := DefaultKeymap()
	got, ok := km.Resolve(CtxAgent, ev(tcell.KeyCtrlN, 0, 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActAgentRerender)
	testutil.Equal(t, km.ActionLabel(ActAgentRerender), "re-render (twice to force)")
}

func TestAgentRerender_NoDefaultCollision(t *testing.T) {
	for _, ctx := range AllContexts {
		for act, spec := range defaultSpecs[ctx] {
			if spec == "ctrl+n" && act != ActAgentRerender {
				t.Errorf("%s: %s also defaults to ctrl+n", ctx, act)
			}
		}
	}
}

// The Claude Code composer owns these readline chords; the default keymap must
// leave every one of them unbound in the agent context so they reach the PTY.
func TestAgentCtx_ComposerChordsNotBound(t *testing.T) {
	km := DefaultKeymap()
	for _, k := range []tcell.Key{tcell.KeyCtrlA, tcell.KeyCtrlE, tcell.KeyCtrlU, tcell.KeyCtrlW, tcell.KeyCtrlK, tcell.KeyCtrlO, tcell.KeyCtrlX, tcell.KeyCtrlB} {
		if act, ok := km.Resolve(CtxAgent, ev(k, 0, 0)); ok {
			t.Errorf("ctrl chord %v unexpectedly bound in CtxAgent to %s", k, act)
		}
	}
}

func TestAgentRerender_PlainKeyRejectedAndRebindHonored(t *testing.T) {
	km, warns := Build(config.Keybindings{Agent: map[string]string{"rerender": "x"}})
	testutil.Equal(t, len(warns), 1)
	testutil.Contains(t, warns[0].Message, "modifier")
	got, ok := km.Resolve(CtxAgent, ev(tcell.KeyCtrlN, 0, 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActAgentRerender)

	km, warns = Build(config.Keybindings{Agent: map[string]string{"rerender": "ctrl+s"}})
	testutil.Equal(t, len(warns), 0)
	got, ok = km.Resolve(CtxAgent, ev(tcell.KeyCtrlS, 0, 0))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActAgentRerender)
	_, ok = km.Resolve(CtxAgent, ev(tcell.KeyCtrlN, 0, 0))
	testutil.False(t, ok)
}

// TestResidentRejectsBareRuneBinding: a modifier-less printable rune would steal
// typing while an agent PTY owns the keyboard, so Build rejects it with a clear
// warning and keeps the default; modified/named keys are accepted.
func TestResidentRejectsBareRuneBinding(t *testing.T) {
	t.Run("bare rune rejected", func(t *testing.T) {
		for _, spec := range []string{"~", "x", "0", "backspace", "delete", "enter", "tab", "escape", "up", "home", "pgdn", "space"} {
			km, warns := Build(config.Keybindings{Global: map[string]string{"resident": spec}})
			testutil.Equal(t, len(warns), 1)
			testutil.Equal(t, warns[0].Action, ActGlobalResident)
			testutil.True(t, strings.Contains(warns[0].Message, "needs a modifier"))
			testutil.True(t, strings.Contains(warns[0].Message, "keeping default"))
			rb, ok := km.BindingFor(CtxGlobal, ActGlobalResident)
			testutil.True(t, ok)
			testutil.Equal(t, rb.String(), `ctrl+\`)
		}
	})
	t.Run("modified accepted", func(t *testing.T) {
		km, warns := Build(config.Keybindings{Global: map[string]string{"resident": "ctrl+x"}})
		testutil.Equal(t, len(warns), 0)
		got, ok := km.Resolve(CtxGlobal, ev(tcell.KeyCtrlX, 0, 0))
		testutil.True(t, ok)
		testutil.Equal(t, got, ActGlobalResident)
		for _, spec := range []string{`ctrl+\`, "ctrl+x", "shift+up"} {
			_, warns := Build(config.Keybindings{Global: map[string]string{"resident": spec}})
			testutil.Equal(t, len(warns), 0)
		}
	})
	t.Run("other global actions keep rune bindings", func(t *testing.T) {
		_, warns := Build(config.Keybindings{Global: map[string]string{"tab_resident": "9"}})
		testutil.Equal(t, len(warns), 0)
	})
}

func TestCoachActionDefaultAndRebind(t *testing.T) {
	km := DefaultKeymap()
	b, ok := km.BindingFor(CtxGlobal, ActGlobalCoach)
	testutil.True(t, ok)
	testutil.Equal(t, b.String(), "ctrl+t")
	testutil.Equal(t, km.ActionLabel(ActGlobalCoach), "hide/show tutorial coach")
	got, ok := km.Resolve(CtxGlobal, tcell.NewEventKey(tcell.KeyCtrlT, 0, tcell.ModCtrl))
	testutil.True(t, ok)
	testutil.Equal(t, got, ActGlobalCoach)
	// No other default in a context reachable with the task list up may share the key.
	for _, ctx := range []Context{CtxGlobal, CtxTaskList, CtxHeraRail, CtxHeraBoard, CtxSettings} {
		for act, bind := range km.Bindings(ctx) {
			if act != ActGlobalCoach && bind.String() == "ctrl+t" {
				t.Errorf("%s/%s also bound to ctrl+t", ctx, act)
			}
		}
	}
}
