package lumi

import (
	"regexp"
	"strings"
)

// Destructive actions are never approved on a caller's say-so alone: deleting,
// force-pushing, merging, spending money and sending messages. The classifier
// is deliberately broad; a false positive costs one explicit confirmation, a
// false negative could approve something irreversible.
var destructiveBash = []struct {
	re     *regexp.Regexp
	reason string
}{
	{regexp.MustCompile(`(^|[;&|\s])(rm|rmdir|unlink|shred)\s`), "deletes files"},
	{regexp.MustCompile(`\bfind\b.*\s-delete\b`), "deletes files"},
	{regexp.MustCompile(`\bgit\s+push\b.*(--force\b|--force-with-lease|--delete\b|\s-f\b|\s\+\S|\s:\S)`), "force-pushes or deletes a remote ref"},
	{regexp.MustCompile(`\bgit\s+(reset\s+--hard|clean\s+-\S*[fd]|branch\s+-D|checkout\s+--\s|restore\s)`), "discards local work"},
	{regexp.MustCompile(`\bgit\s+merge\b`), "merges"},
	{regexp.MustCompile(`\bgh\s+pr\s+(merge|close)\b`), "merges or closes a pull request"},
	{regexp.MustCompile(`\bgh\s+(release|repo)\s+(create|delete)\b`), "publishes or deletes on GitHub"},
	{regexp.MustCompile(`(?i)\b(drop\s+(table|database|schema)|truncate\s+table|delete\s+from)\b`), "deletes data"},
	{regexp.MustCompile(`\b(kubectl\s+delete|terraform\s+(apply|destroy)|docker\s+(rm|rmi|system\s+prune))\b`), "deletes infrastructure"},
	{regexp.MustCompile(`\baws\b.*\b(delete|terminate|remove|rm)\b`), "deletes cloud resources"},
	{regexp.MustCompile(`(?i)\bcurl\b.*(-X|--request)\s*(POST|PUT|PATCH|DELETE)`), "sends a mutating web request"},
	{regexp.MustCompile(`(?i)\b(sendmail|mailx?|slack|twilio|stripe)\b`), "sends a message or spends money"},
	{regexp.MustCompile(`\b(npm|yarn|pnpm)\s+publish\b|\bcargo\s+publish\b|\btwine\s+upload\b`), "publishes a package"},
}

var destructiveToolName = regexp.MustCompile(`(?i)(send|delete|trash|remove|merge|purchase|pay|charge|transfer|forward|reply|post_message|publish|spawn)`)

// DestructiveTool reports why a tool call must be confirmed, or "".
func DestructiveTool(name, bashCmd, summary string) string {
	if name == "Bash" {
		for _, d := range destructiveBash {
			if d.re.MatchString(bashCmd) {
				return d.reason
			}
		}
		return ""
	}
	if strings.HasPrefix(name, "mcp__") && destructiveToolName.MatchString(name) {
		return "an external tool that sends, deletes or spends (" + name + ")"
	}
	return ""
}

var destructiveWords = regexp.MustCompile(`(?i)\b(delete|remove|force[- ]push|merge|send|pay|purchase|drop|wipe|destroy|overwrite|publish)\b`)

// DestructiveText reports why an option label reads as destructive, or "".
func DestructiveText(label string) string {
	if m := destructiveWords.FindString(label); m != "" {
		return "mentions " + strings.ToLower(m)
	}
	return ""
}
