package profiles

import (
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

// seedLoader points at the embeddable seed files under internal/profiles/seeds/
// (the same files go:embed picks up in seeds.go). Tests run with CWD = the
// package dir, so this is a plain relative subdirectory.
func seedLoader() *Loader {
	return &Loader{LibraryDir: "seeds"}
}

func TestSeeds_EachValidates(t *testing.T) {
	l := seedLoader()
	for _, name := range []string{"default", "lean", "customer_grade"} {
		t.Run(name, func(t *testing.T) {
			p, errs := l.ValidateName(name, config.Config{}, testKnownModels, nil)
			testutil.NotNil(t, p)
			if len(errs) != 0 {
				t.Fatalf("seed %q failed validation: %s", name, errorsText(errs))
			}
		})
	}
}

func TestSeeds_DefaultCoversAllArchetypes(t *testing.T) {
	p, err := seedLoader().Load("default")
	testutil.NoError(t, err)
	for _, name := range CanonicalArchetypes {
		a, ok := p.Archetype[name]
		if !ok {
			t.Errorf("default seed missing archetype %q", name)
			continue
		}
		if a.Models["claude"] == "" || a.Models["codex"] == "" {
			t.Errorf("default seed archetype %q lacks a Claude or Codex model", name)
		}
	}
	testutil.Equal(t, len(p.Archetype), len(CanonicalArchetypes))
}

func TestSeeds_LeanAndCustomerGradeExtendDefault(t *testing.T) {
	l := seedLoader()

	lean, err := l.Load("lean")
	testutil.NoError(t, err)
	// lean inherits default's model allocation...
	testutil.Equal(t, lean.Archetype["code_slice"].Models["claude"], "sonnet")
	testutil.Equal(t, lean.Archetype["brainstorm"].Models["claude"], "opus")
	// ...and expresses its own rigor.
	testutil.Equal(t, lean.Rigor.ReviewPasses, 1)
	testutil.False(t, lean.Rigor.Gating)

	cg, err := l.Load("customer_grade")
	testutil.NoError(t, err)
	testutil.Equal(t, cg.Archetype["code_slice"].Models["claude"], "sonnet") // inherited
	testutil.Equal(t, cg.Rigor.ReviewPasses, 2)
	testutil.True(t, cg.Rigor.Gating)
	testutil.True(t, cg.Rigor.SecuritySpotCheck)
	// customer_grade carries an opaque panel block.
	testutil.True(t, cg.PanelPresent)
}

func TestSeeds_DefaultArchetypeDefaultsMatchFramework(t *testing.T) {
	p, err := seedLoader().Load("default")
	testutil.NoError(t, err)
	want := map[string]string{
		"brainstorm":      "opus",
		"orchestrator":    "sonnet",
		"big_build":       "sonnet",
		"code_slice":      "sonnet",
		"bug_fix":         "sonnet",
		"review":          "opus",
		"security_review": "opus",
		"synthesis":       "sonnet",
		"spec_audit":      "sonnet",
		"ci_loop":         "haiku",
		"verify":          "haiku",
		"recovery":        "sonnet",
		"docs":            "haiku",
	}
	for name, model := range want {
		testutil.Equal(t, p.Archetype[name].Models["claude"], model)
	}
	// brainstorm carries the high-effort hint from §2.
	testutil.Equal(t, p.Archetype["brainstorm"].Effort, "high")
}

// TestSeeds_CodexGPT62Tiers pins every seed archetype to one of the two
// selectable Codex ids. There is no GPT-6.2 Luna, so the former gpt-6-luna
// archetypes (ci_loop, verify, docs) run on gpt-6.2-sol.
func TestSeeds_CodexGPT62Tiers(t *testing.T) {
	for _, name := range []string{"default", "lean", "customer_grade"} {
		t.Run(name, func(t *testing.T) {
			p, err := seedLoader().Load(name)
			testutil.NoError(t, err)
			for _, archetype := range CanonicalArchetypes {
				t.Run(archetype, func(t *testing.T) {
					want := "gpt-6.2-sol"
					switch archetype {
					case "brainstorm", "review", "security_review":
						want = "gpt-6.2-astra"
					case "orchestrator", "big_build", "spec_audit":
						if name == "customer_grade" {
							want = "gpt-6.2-astra"
						}
					}
					testutil.Equal(t, p.Archetype[archetype].Models["codex"], want)
				})
			}
		})
	}
}
