package agent

import "strings"

// browserCommandArgs decodes static shell quoting without executing a shell.
// Expansion, operators and other dynamic shell syntax are deliberately not a
// supported configuration source: their effective argv cannot be inventoried.
func browserCommandArgs(command string) ([]string, bool) {
	var args []string
	var word strings.Builder
	var quote byte
	started := false
	flush := func() {
		if started {
			args = append(args, word.String())
			word.Reset()
			started = false
		}
	}
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			} else {
				word.WriteByte(c)
			}
			continue
		}
		if c == '\\' {
			if i+1 == len(command) {
				return nil, false
			}
			next := command[i+1]
			if quote == '"' && !strings.ContainsRune("$`\"\\\n", rune(next)) {
				word.WriteByte(c)
				continue
			}
			i++
			if next != '\n' {
				word.WriteByte(next)
				started = true
			}
			continue
		}
		if quote == '"' {
			if c == '"' {
				quote = 0
				continue
			}
			if c == '$' || c == '`' {
				return nil, false
			}
			word.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t':
			flush()
		case '\'', '"':
			quote, started = c, true
		case '$', '`', ';', '&', '|', '<', '>', '(', ')', '*', '?', '[', ']', '{', '}', '~', '#', '\n', '\r', 0:
			return nil, false
		default:
			word.WriteByte(c)
			started = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	flush()
	return args, len(args) > 0
}
