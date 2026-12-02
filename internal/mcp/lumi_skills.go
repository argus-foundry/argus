package mcp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/argus-foundry/argus/internal/skills"
)

const (
	maxSkillBodyBytes = 64 << 10
	maxSkillReadBytes = 64 << 10
)

var (
	skillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	// credentialRe matches common credential shapes; a saved skill must never
	// carry a secret out of a task's result.
	credentialRe = regexp.MustCompile(`AKIA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|sk-[A-Za-z0-9_-]{20,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}|ASIA[0-9A-Z]{16}|github_pat_[A-Za-z0-9_]{20,}|ntn_[A-Za-z0-9]{20,}|sntrys_[A-Za-z0-9]{20,}|pdkey_[A-Za-z0-9]{10,}|\bdd[a-z]{1,2}[0-9a-f]{30,}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
)

type skillEntry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"` // builtin, user or draft
}

func skillRoots(d LumiSkillDirs) []struct{ label, dir string } {
	var out []struct{ label, dir string }
	if d.User != "" {
		out = append(out, struct{ label, dir string }{"user", d.User})
	}
	if d.Drafts != "" {
		out = append(out, struct{ label, dir string }{"draft", d.Drafts})
	}
	return out
}

func listSkills(d LumiSkillDirs) []skillEntry {
	seen := map[string]bool{}
	var out []skillEntry
	for _, r := range skillRoots(d) {
		for _, it := range skills.LoadSkillsFrom(filepath.Join(r.dir, "nonexistent-config"), []string{r.dir}) {
			if seen[it.Name] || strings.Contains(it.Name, ":") {
				continue
			}
			seen[it.Name] = true
			out = append(out, skillEntry{Name: it.Name, Description: it.Description, Source: r.label})
		}
	}
	for _, it := range skills.BuiltinItems() {
		if !seen[it.Name] {
			seen[it.Name] = true
			out = append(out, skillEntry{Name: it.Name, Description: it.Description, Source: "builtin"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func lumiSkillList(id interface{}, d LumiSkillDirs, query string) *Response {
	all := listSkills(d)
	q := strings.ToLower(strings.TrimSpace(query))
	var rows []skillEntry
	for _, e := range all {
		if q == "" || strings.Contains(strings.ToLower(e.Name+" "+e.Description), q) {
			rows = append(rows, e)
		}
	}
	speech := fmt.Sprintf("%d skills.", len(rows))
	if len(rows) == 0 {
		speech = "No skills match."
	} else if len(rows) <= 5 {
		names := make([]string, len(rows))
		for i, r := range rows {
			names[i] = r.Name
		}
		speech = fmt.Sprintf("%d skills: %s.", len(rows), strings.Join(names, ", "))
	}
	return lumiOK(id, speech, lumiOut{"skills": rows})
}

func lumiSkillRead(id interface{}, d LumiSkillDirs, name string) *Response {
	name = strings.TrimSpace(name)
	if !skillNameRe.MatchString(name) {
		return lumiFail(id, "bad_name", "That isn't a valid skill name.", nil)
	}
	for _, r := range skillRoots(d) {
		b, err := os.ReadFile(filepath.Join(r.dir, name, "SKILL.md"))
		if err == nil {
			return skillBody(id, name, r.label, string(b))
		}
	}
	if body, ok := skills.ReadBuiltin(name); ok {
		return skillBody(id, name, "builtin", body)
	}
	return lumiFail(id, "not_found", "I can't find a skill called "+name+".", nil)
}

func skillBody(id interface{}, name, source, body string) *Response {
	truncated := false
	if len(body) > maxSkillReadBytes {
		body, truncated = body[:maxSkillReadBytes], true
	}
	return lumiOK(id, "Read the "+name+" skill.", lumiOut{"name": name, "source": source, "content": body, "truncated": truncated})
}

func (s *Server) lumiSkillSave(id interface{}, d LumiSkillDirs, sess LumiSession, p lumiArgs) *Response {
	if d.Drafts == "" {
		return lumiFail(id, "unavailable", "Saving skills isn't configured.", nil)
	}
	name := strings.TrimSpace(p.SkillName)
	desc := strings.Join(strings.Fields(p.Description), " ")
	if !skillNameRe.MatchString(name) {
		return lumiFail(id, "bad_name", "Skill names are lowercase words joined with hyphens, up to 64 characters.", nil)
	}
	if desc == "" || len(desc) > 600 {
		return lumiFail(id, "bad_description", "I need a one sentence description under 600 characters.", nil)
	}
	body := strings.TrimSpace(p.Body)
	if body == "" && s.taskDB != nil {
		if t, err := s.taskDB.Get(sess.ID); err == nil && t != nil {
			body = strings.TrimSpace(t.Result)
		}
	}
	switch {
	case body == "":
		return lumiFail(id, "no_body", sess.Name+" has no result to save. Pass body.", nil)
	case len(body) > maxSkillBodyBytes:
		return lumiFail(id, "too_long", "That skill is too long.", nil)
	case credentialRe.MatchString(body) || credentialRe.MatchString(desc):
		return lumiFail(id, "credential", "That text looks like it contains a credential, so I didn't save it.", nil)
	}
	for _, e := range listSkills(d) {
		if e.Name == name {
			return lumiFail(id, "exists", "A skill called "+name+" already exists. Pick another name.", nil)
		}
	}
	dir := filepath.Join(d.Drafts, name)
	if err := os.MkdirAll(d.Drafts, 0o755); err != nil {
		return lumiFail(id, "write_failed", "I couldn't create the drafts folder.", nil)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return lumiFail(id, "exists", "A draft called "+name+" already exists.", nil)
		}
		return lumiFail(id, "write_failed", "I couldn't create the draft.", nil)
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %q\n---\n\n%s\n", name, desc, body)
	path := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		_ = os.Remove(dir)
		return lumiFail(id, "write_failed", "I couldn't write the draft.", nil)
	}
	return lumiOK(id, "Saved "+name+" as a draft. It isn't live until it's promoted.", lumiOut{"name": name, "path": path, "source": "draft", "task_id": sess.ID})
}
