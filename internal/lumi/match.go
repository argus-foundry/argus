package lumi

import (
	"sort"
	"strings"
	"unicode"
)

// Candidate is a name that can be matched by a spoken phrase.
type Candidate struct {
	ID      string
	Name    string
	Project string
}

// Match is a scored candidate.
type Match struct {
	Candidate
	Score int
}

// normalize lower-cases and reduces a name or phrase to space-separated
// alphanumeric words, so "Fix-Login bug" and "fix login bug" compare equal.
func normalize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// score rates how well phrase names the candidate. 100 is exact, 80 is a
// prefix, 60 contains every spoken word in order-free fashion, 0 is no match.
func score(phrase, name []string) int {
	if len(phrase) == 0 || len(name) == 0 {
		return 0
	}
	p, n := strings.Join(phrase, " "), strings.Join(name, " ")
	switch {
	case p == n:
		return 100
	case strings.HasPrefix(n, p):
		return 80
	}
	set := map[string]bool{}
	for _, w := range name {
		set[w] = true
	}
	hits := 0
	for _, w := range phrase {
		if set[w] {
			hits++
		} else if len(w) >= 3 && strings.Contains(n, w) {
			hits++
		}
	}
	if hits == len(phrase) {
		return 60
	}
	return 0
}

// FindByName ranks candidates against a spoken phrase, best first. When project
// is non-empty only that project's candidates are considered.
func FindByName(phrase, project string, cands []Candidate) []Match {
	words := normalize(phrase)
	var out []Match
	for _, c := range cands {
		if project != "" && !strings.EqualFold(c.Project, project) {
			continue
		}
		if s := score(words, normalize(c.Name)); s > 0 {
			out = append(out, Match{Candidate: c, Score: s})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// Best returns the single unambiguous best match: the top score must be unique.
func Best(ms []Match) (Match, bool) {
	if len(ms) == 0 || (len(ms) > 1 && ms[1].Score == ms[0].Score) {
		return Match{}, false
	}
	return ms[0], true
}

var modelAliases = map[string]string{
	"sonnet": "sonnet", "opus": "opus", "haiku": "haiku", "fable": "fable", "mythos": "mythos",
	"sonnet 5.5": "claude-sonnet-5-5", "sonnet five": "claude-sonnet-5-5", "sonnet 5": "claude-sonnet-5-5",
	"opus 5.5": "claude-opus-5-5", "opus five": "claude-opus-5-5", "opus 5": "claude-opus-5-5",
	"haiku 5.5": "claude-haiku-5-5", "haiku five": "claude-haiku-5-5", "haiku 5": "claude-haiku-5-5",
	"fable 5.2": "claude-fable-5-2", "fable five": "claude-fable-5-2", "fable 5": "claude-fable-5-2",
	"mythos 5.1": "claude-mythos-5-1", "mythos five": "claude-mythos-5-1", "mythos 5": "claude-mythos-5-1",
	"claude mythos 5 1": "claude-mythos-5-1",
}

// ResolveModel maps a spoken model alias to the value passed to the backend.
// Anything unknown passes through unchanged with known=false so an explicit
// model id still works.
func ResolveModel(spoken string) (model string, known bool) {
	key := strings.Join(normalizeModel(spoken), " ")
	if key == "" {
		return "", true
	}
	if m, ok := modelAliases[key]; ok {
		return m, true
	}
	return strings.TrimSpace(spoken), false
}

func normalizeModel(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == ' ' || r == '-' || r == '_'
	})
}

// ModelAliases lists the spoken aliases, sorted, for the project/model listing.
func ModelAliases() []string {
	out := make([]string, 0, len(modelAliases))
	for k := range modelAliases {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
