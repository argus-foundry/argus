package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/argus-foundry/argus/internal/lumi"
	"github.com/argus-foundry/argus/internal/model"
)

func respText(r *Response) (string, bool) {
	res, ok := r.Result.(ToolCallResult)
	if !ok || len(res.Content) == 0 {
		return "", true
	}
	return res.Content[0].Text, res.IsError
}

func (s *Server) lumiProjects(ctx context.Context, id interface{}, b LumiBackend) *Response {
	names, err := b.Projects(ctx)
	if err != nil {
		return lumiFail(id, "failed", "I couldn't read the projects.", nil)
	}
	speech := "No projects yet."
	if len(names) > 0 {
		spoken := make([]string, len(names))
		for i, n := range names {
			spoken[i] = strings.NewReplacer("-", " ", "_", " ").Replace(n)
		}
		speech = fmt.Sprintf("%d projects: %s.", len(names), strings.Join(spoken, ", "))
	}
	return lumiOK(id, speech, lumiOut{"projects": names, "model_aliases": lumi.ModelAliases()})
}

func resolveProject(spoken string, names []string) (string, []string) {
	for _, n := range names {
		if strings.EqualFold(n, spoken) {
			return n, nil
		}
	}
	cands := make([]lumi.Candidate, len(names))
	for i, n := range names {
		cands[i] = lumi.Candidate{ID: n, Name: n}
	}
	ms := lumi.FindByName(spoken, "", cands)
	if m, ok := lumi.Best(ms); ok {
		return m.ID, nil
	}
	var opts []string
	for i, m := range ms {
		if i < 5 {
			opts = append(opts, m.ID)
		}
	}
	return "", opts
}

func taskBrief(t *model.Task) map[string]interface{} {
	return map[string]interface{}{
		"id": t.ID, "name": t.Name, "project": t.Project, "status": t.Status.String(), "branch": t.Branch, "model": t.Model,
	}
}

func (s *Server) lumiStart(ctx context.Context, id interface{}, b LumiBackend, p lumiArgs, fromTask string) *Response {
	if !s.taskMgmtEnabled() {
		return lumiFail(id, "unavailable", "Task creation isn't available.", nil)
	}
	if strings.TrimSpace(p.Project) == "" || strings.TrimSpace(p.Prompt) == "" {
		return lumiFail(id, "missing_fields", "I need a project and a prompt.", nil)
	}
	names, err := b.Projects(ctx)
	if err != nil {
		return lumiFail(id, "failed", "I couldn't read the projects.", nil)
	}
	project, opts := resolveProject(strings.TrimSpace(p.Project), names)
	if project == "" {
		if len(opts) > 0 {
			return lumiFail(id, "ambiguous_project", fmt.Sprintf("Which project: %s?", strings.Join(opts, ", ")), lumiOut{"projects": opts})
		}
		return lumiFail(id, "unknown_project", "I don't know a project called "+p.Project+".", lumiOut{"projects": names})
	}
	name := strings.Join(strings.Fields(p.Name), "-")
	if name == "" {
		name = strings.Join(strings.Fields(truncatePromptToName(p.Prompt)), "-")
	}
	if existing, err := s.taskDB.FindByNameProject(name, project); err != nil {
		return lumiFail(id, "failed", "I couldn't check for an existing task.", nil)
	} else if existing != nil {
		return lumiOK(id, fmt.Sprintf("%s already exists in %s, status %s. I didn't start another.", existing.Name, project, existing.Status.String()),
			lumiOut{"created": false, "task": taskBrief(existing)})
	}
	modelName, known := lumi.ResolveModel(p.Model)
	args, _ := json.Marshal(map[string]interface{}{"name": name, "prompt": p.Prompt, "project": project, "model": modelName})
	text, isErr := respText(s.toolTaskCreate(id, args, fromTask))
	if isErr {
		return lumiFail(id, "create_failed", "I couldn't create that task.", lumiOut{"detail": text})
	}
	out := lumiOut{"created": true}
	speech := "Started " + name + " in " + project + "."
	if t, err := s.taskDB.FindByNameProject(name, project); err == nil && t != nil {
		out["task"] = taskBrief(t)
	}
	if !known && modelName != "" {
		out["model_note"] = "unrecognized model alias passed through as " + modelName
		speech += " I passed the model name through unchanged."
	}
	return lumiOK(id, speech, out)
}
