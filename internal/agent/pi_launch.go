package agent

import (
	"strings"

	"github.com/argus-foundry/argus/internal/ollama"
)

const piDefaultModel = "anthropic/claude-sonnet-5"

// piLaunchModels selects both the --model to append and the local model to
// preload. Argus deliberately doesn't infer Ollama from a bare model name or
// read Pi's saved settings/transcript for a provider that wasn't requested.
func piLaunchModels(command *string, resolved string, resuming bool) (inject, preload string) {
	words, err := splitShellWords(*command)
	if err != nil || len(words) == 0 {
		// Leave malformed commands to the shell; don't guess what to preload.
		return "", ""
	}
	var provider, model string
	var providerFlags [][2]int
	var hasCommandModel bool
flags:
	for i := 1; i < len(words); i++ {
		flag := words[i].value
		switch flag {
		case "--":
			break flags
		case "--continue", "-c", "--resume", "-r":
			resuming = true
		case "--session", "--fork", "--provider", "--model",
			"--api-key", "--system-prompt", "--append-system-prompt", "--name", "-n",
			"--mode", "--session-dir", "--session-id", "--models", "--thinking",
			"--tools", "-t", "--exclude-tools", "-xt", "--export",
			"--extension", "-e", "--skill", "--prompt-template":
			if i+1 == len(words) {
				return "", ""
			}
			i++
			value := words[i].value
			switch flag {
			case "--session", "--fork":
				resuming = true
			case "--provider":
				provider = value
				providerFlags = append(providerFlags, [2]int{words[i-2].end, words[i].end})
			case "--model":
				model, hasCommandModel = value, true
			}
		default:
			if strings.HasPrefix(flag, "--model=") {
				// Keep the existing no-injection behavior for this spelling;
				// Pi's native parser requires a separate value, so don't preload.
				model, hasCommandModel = "", true
			}
		}
	}
	if !hasCommandModel {
		model = resolved
		if model == "" && !resuming {
			switch {
			case provider == "":
				model = piDefaultModel
			case strings.EqualFold(provider, "ollama"):
				model = ollama.DefaultModel
			}
		}
		inject = model
	}
	if resuming && !hasCommandModel && model == "" {
		// Pi rejects --provider without --model even on resume. A provider
		// alone isn't a model override: remove it so Pi restores the saved one.
		for i := len(providerFlags) - 1; i >= 0; i-- {
			start, end := providerFlags[i][0], providerFlags[i][1]
			*command = (*command)[:start] + (*command)[end:]
		}
	}
	if provider != "" && !strings.EqualFold(provider, "ollama") {
		// Pi constrains model lookup to --provider when present.
		return inject, ""
	}
	if prefix, id, qualified := strings.Cut(model, "/"); qualified && strings.EqualFold(prefix, "ollama") {
		model = id
	} else if provider == "" {
		return inject, ""
	}
	// With --provider ollama, a bare model ID can itself contain slashes
	// (e.g. hf.co/org/model:tag). Preserve them when preloading.
	if colon := strings.LastIndexByte(model, ':'); colon >= 0 {
		switch model[colon+1:] {
		case "off", "minimal", "low", "medium", "high", "xhigh", "max":
			model = model[:colon]
		}
	}
	return inject, model
}
