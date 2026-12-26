package config

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// AssistantsConfig names the external assistants tasks can send notes to.
type AssistantsConfig struct {
	Default string                     `toml:"default"`
	Targets map[string]AssistantTarget `toml:"targets"`
}

// AssistantTarget is one webhook. Secret is a bearer token or an env://, keychain:// or op:// source.
type AssistantTarget struct {
	WebhookURL string `toml:"webhook_url" json:"webhook_url"`
	Secret     string `toml:"secret" json:"secret,omitempty"`
}

var assistantNameRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidateAssistantName accepts letters, digits, - and _.
func ValidateAssistantName(name string) error {
	if !assistantNameRE.MatchString(name) {
		return errors.New("use letters, digits, - and _ only")
	}
	return nil
}

// ValidateWebhookURL requires an absolute http(s) URL without userinfo. Errors never echo the URL.
func ValidateWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("webhook_url must be an absolute http or https URL")
	}
	if u.User != nil {
		return errors.New("webhook_url must not carry credentials; use secret")
	}
	return nil
}

// Names returns the configured target names, sorted.
func (a AssistantsConfig) Names() []string {
	names := make([]string, 0, len(a.Targets))
	for n := range a.Targets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Lookup finds a target case-insensitively; an exact match wins.
func (a AssistantsConfig) Lookup(name string) (string, AssistantTarget, bool) {
	if t, ok := a.Targets[name]; ok {
		return name, t, true
	}
	for _, n := range a.Names() {
		if strings.EqualFold(n, name) {
			return n, a.Targets[n], true
		}
	}
	return "", AssistantTarget{}, false
}

// Resolve picks the target for a requested agent and the agent name to send.
func (a AssistantsConfig) Resolve(requested string) (name, agent string, target AssistantTarget, err error) {
	requested = strings.TrimSpace(requested)
	if len(a.Targets) == 0 {
		return "", "", AssistantTarget{}, errors.New("no assistant webhook is configured (add one in Settings → Assistants or [assistants] in config.toml)")
	}
	if requested != "" {
		if n, t, ok := a.Lookup(requested); ok {
			return n, n, t, nil
		}
	}
	if n, t, ok := a.Lookup(a.Default); ok && a.Default != "" {
		if requested == "" {
			return n, n, t, nil
		}
		return n, requested, t, nil
	}
	what := "no default assistant is configured"
	if requested != "" {
		what = fmt.Sprintf("assistant %q is not configured and there is no default", requested)
	}
	return "", "", AssistantTarget{}, fmt.Errorf("%s; configured targets: %s", what, strings.Join(a.Names(), ", "))
}
