// Package links extracts http/https URLs from raw terminal output.
//
// Used by the TUI's fuzzy link picker (ctrl+l in agent view) and by the
// web app's "Open link" overflow action. The extraction logic lives here
// so it can be shared without dragging in tview / tcell dependencies.
package links

import (
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxURLBytes   = 4096
	maxLabelRunes = 120
)

// Link represents a URL extracted from content with an optional display label.
type Link struct {
	Label string `json:"label"` // markdown link text, or the URL itself for bare URLs
	URL   string `json:"url"`
	IsPR  bool   `json:"isPR"` // URL points at a github.com pull request
}

// prPathRe captures the PR path prefix and number without leading zeros.
// The numeric segment must end before a slash or the end of the path.
var prPathRe = regexp.MustCompile(`^(/[^/]+/[^/]+/pull/)0*(\d+)(?:/|$)`)

// IsPR reports whether the URL points at a github.com pull request using
// the same path matching as Extract.
func IsPR(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return githubPRPath(u) != ""
}

func githubPRPath(u *url.URL) string {
	if !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	match := prPathRe.FindStringSubmatch(u.Path)
	if match == nil {
		return ""
	}
	return match[1] + match[2]
}

// hasAmbiguousPRPath detects segments and separators whose interpretation can
// change the destination when a browser opens the URL.
func hasAmbiguousPRPath(u *url.URL) bool {
	if strings.ContainsRune(u.Path, '\\') || strings.Count(u.EscapedPath(), "/") != strings.Count(u.Path, "/") {
		return true
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

// mdLinkRe locates explicit [text](url) candidates, including malformed
// targets with whitespace. Those targets must not reach the bare URL scan.
var mdLinkRe = regexp.MustCompile(`\[([^\[\]]*)\]\(([\p{Z}\p{Cc}]*https?://[^()]*(?:\([^()]*\)[^()]*)*)\)`)

// bareLinkRe stops at Unicode whitespace, controls and surrounding punctuation
// that would otherwise splice formatted or structured text into the URL.
var bareLinkRe = regexp.MustCompile(`https?://[^\p{Z}\p{Cc})\]<>"\x60{}]+`)

// osc8Re matches one complete OSC 8 tag. Group 1 is its target (empty on close).
var osc8Re = regexp.MustCompile(`^\x1b\]8;[^;]*;([^\x07\x1b]*)(?:\x07|\x1b\\)$`)

// ansiRe matches ANSI escape sequences (CSI, OSC, simple escapes).
// Also consumes unfinished or cancelled OSC payloads so a partial hyperlink
// never exposes its target to the bare URL matcher.
var ansiRe = regexp.MustCompile(`\x1b(?:\[[\x20-\x3f]*[\x40-\x7e]|\][^\x07\x18\x1a\x1b]*(?:[\x07\x18\x1a]|\x1b\\)?|[()][0-9A-B]|[78DEHM])`)

// stripANSI removes formatting while preserving valid OSC 8 targets for
// extraction. SGR disappears to preserve mid-URL colors; other escapes leave
// a line break so text from different screen positions can't form one label.
func stripANSI(s string) string {
	return ansiRe.ReplaceAllStringFunc(s, func(seq string) string {
		if seq[1] == '[' && seq[len(seq)-1] == 'm' {
			return ""
		}
		if strings.HasPrefix(seq, "\x1b]8;") {
			if m := osc8Re.FindStringSubmatch(seq); m != nil && validURLText(m[1]) {
				return "\n" + m[1] + "\n"
			}
		}
		return "\n"
	})
}

func validURLText(raw string) bool {
	return len(raw) <= maxURLBytes &&
		(strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://")) &&
		strings.IndexFunc(raw, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		}) < 0
}

// pickerLabel returns the safe display label, or "" to show only the URL.
func pickerLabel(label string) string {
	if strings.IndexFunc(label, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) >= 0 {
		return ""
	}
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > maxLabelRunes {
		return ""
	}
	return label
}

// cleanURL strips trailing punctuation that is not part of the URL.
// Some chars (`, {, }) are also excluded by bareLinkRe but are kept here
// as a safety net for URLs extracted via mdLinkRe or osc8Re.
func cleanURL(u string) string {
	// Byte indexing is safe here — all stripped chars are single-byte ASCII.
	for len(u) > 0 {
		last := u[len(u)-1]
		switch last {
		case '.', ',', ';', ':', '\'', '"', '`', '{', '}', '*':
			u = u[:len(u)-1]
		default:
			return u
		}
	}
	return u
}

// stripEscapedLineEndings removes literal LF and CRLF markers left by
// serialized output without decoding any URL data.
func stripEscapedLineEndings(raw string) string {
	for strings.HasSuffix(raw, `\n`) {
		if before, ok := strings.CutSuffix(raw, `\r\n`); ok {
			raw = before
		} else {
			raw = raw[:len(raw)-2]
		}
	}
	return raw
}

// isTruncatedURL returns true if the URL contains a truncation marker.
// Unicode ellipsis (…) can appear anywhere; ASCII "..." is only checked as a
// suffix to avoid false-positives on legitimate URLs (e.g. GitHub compare ranges).
func isTruncatedURL(raw string) bool {
	return strings.Contains(raw, "…") || strings.HasSuffix(raw, "...")
}

// hasValidHost returns true if the URL has a host that looks complete:
// an IP literal, the literal "localhost", or a DNS name whose final label
// (TLD) is at least 2 characters starting with a letter. This filters out
// in-progress matches like `https://gi` that the agent is still streaming
// — they have no TLD yet and would 404 if opened.
func hasValidHost(host string) bool {
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if host == "localhost" {
		return true
	}
	// Reject hostnames with a leading or trailing dot (`.example.com`,
	// `example.com.`). The trailing-dot FQDN form is technically legal but
	// `cleanURL` already strips it, so seeing one here means the input was
	// malformed. Leading dots aren't valid DNS names at all.
	if host[0] == '.' || host[len(host)-1] == '.' {
		return false
	}
	idx := strings.LastIndexByte(host, '.')
	// No dot at all → no TLD (e.g. `https://gi`).
	if idx < 0 {
		return false
	}
	tld := host[idx+1:]
	if len(tld) < 2 {
		return false
	}
	// TLDs must start with a letter; remaining chars may be letters, digits,
	// or hyphens (covers IDN punycode like `xn--p1ai`).
	if !isASCIILetter(tld[0]) {
		return false
	}
	for i := 1; i < len(tld); i++ {
		c := tld[i]
		if !isASCIILetter(c) && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// Extract returns unique http/https URLs from content that may contain ANSI
// escape sequences (e.g. raw PTY session logs). GitHub PR links use the base
// PR URL. Markdown labels take precedence over bare URL labels.
func Extract(content string) []Link {
	// Strip ANSI escape sequences so terminal formatting doesn't pollute URLs.
	content = stripANSI(content)

	type linkPosition struct {
		index    int
		hasLabel bool
	}
	seen := make(map[string]linkPosition)
	var out []Link

	add := func(raw, label string) {
		if !validURLText(raw) {
			return
		}
		raw = stripEscapedLineEndings(raw)
		if isTruncatedURL(raw) {
			return
		}
		destination := cleanURL(raw)
		parsed, err := url.Parse(destination)
		if err != nil || !hasValidHost(parsed.Hostname()) {
			return
		}
		key := destination
		prPath := githubPRPath(parsed)
		normalizePR := prPath != "" && parsed.User == nil &&
			strings.EqualFold(parsed.Host, "github.com") && !hasAmbiguousPRPath(parsed)
		if normalizePR {
			base := url.URL{Scheme: "https", Host: "github.com", Path: prPath}
			destination = base.String()
			key = strings.ToLower(destination)
		}
		if position, ok := seen[key]; ok {
			if normalizePR && !position.hasLabel && label != "" {
				out[position.index].Label = label
				position.hasLabel = true
				seen[key] = position
			}
			return
		}
		seen[key] = linkPosition{index: len(out), hasLabel: label != ""}
		if label == "" {
			label = destination
		}
		out = append(out, Link{Label: label, URL: destination, IsPR: prPath != ""})
	}

	// Prefer valid Markdown labels over bare URLs for the same destination.
	markdown := mdLinkRe.FindAllStringSubmatchIndex(content, -1)
	for _, m := range markdown {
		add(content[m[4]:m[5]], pickerLabel(content[m[2]:m[3]]))
	}

	// Scan around explicit destinations, not inside them. Otherwise a rejected
	// target containing whitespace would reappear as a clickable URL prefix.
	addBare := func(part string) {
		for _, raw := range bareLinkRe.FindAllString(part, -1) {
			add(raw, "")
		}
	}
	start := 0
	for _, m := range markdown {
		addBare(content[start:m[4]])
		start = m[5]
	}
	addBare(content[start:])

	// PR links lead the list — they're almost always the one the user wants to
	// open. Stable so relative order within the PR and non-PR groups is the
	// extraction order. Every consumer (TUI pickers, web modal, REST endpoint)
	// renders this order verbatim, so sorting once here orders all surfaces.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].IsPR && !out[j].IsPR
	})

	return out
}
