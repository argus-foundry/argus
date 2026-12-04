package agent

import (
	"path/filepath"
	"strings"
)

// browserLauncherArgs resolves only supported launcher argv grammars. Once the
// actual entrypoint is unrelated, subsequent package/path mentions are data.
func browserLauncherArgs(s browserServer) ([]string, browserServerKind) {
	base, args := filepath.Base(s.Command), s.Args
	ambiguous := func() ([]string, browserServerKind) {
		joined := strings.Join(append([]string{s.Command}, s.Args...), " ")
		if strings.Contains(joined, "@playwright/mcp") || strings.Contains(joined, "playwright-mcp") {
			return nil, browserAmbiguous
		}
		return nil, browserOther
	}
	if base == "playwright-mcp" {
		return args, browserOwned
	}
	if base == "node" {
		for len(args) > 0 {
			arg := args[0]
			if arg == "--" {
				args = args[1:]
				break
			}
			if !strings.HasPrefix(arg, "-") {
				break
			}
			name, value, assigned := strings.Cut(arg, "=")
			switch name {
			case "--no-warnings", "--trace-warnings", "--enable-source-maps", "--inspect", "--inspect-brk":
				args = args[1:]
			case "--require", "-r", "--import", "--loader", "--experimental-loader", "--conditions", "-C":
				if assigned {
					if strings.Contains(value, "@playwright/mcp") {
						return ambiguous()
					}
					args = args[1:]
					continue
				}
				if len(args) < 2 {
					return ambiguous()
				}
				if strings.Contains(args[1], "@playwright/mcp") {
					return ambiguous()
				}
				args = args[2:]
			default:
				return ambiguous()
			}
		}
		if len(args) > 0 && strings.HasSuffix(filepath.ToSlash(args[0]), "/node_modules/@playwright/mcp/cli.js") {
			return args[1:], browserOwned
		}
		return nil, browserOther
	}
	if base == "npm" || base == "pnpm" {
		if len(args) == 0 {
			return nil, browserOther
		}
		if args[0] != "exec" && !(base == "pnpm" && args[0] == "dlx") {
			if strings.HasPrefix(args[0], "-") {
				return ambiguous()
			}
			return nil, browserOther
		}
		args = args[1:]
	} else if base != "npx" && base != "bunx" {
		return ambiguous()
	}
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			args = args[1:]
			break
		}
		if !strings.HasPrefix(arg, "-") {
			break
		}
		name, _, assigned := strings.Cut(arg, "=")
		switch name {
		case "-y", "--yes", "--no", "-q", "--quiet", "--offline", "--prefer-offline", "--prefer-online", "--ignore-scripts", "--bun":
			args = args[1:]
		case "--package", "-p", "--registry", "--cache", "--userconfig", "--prefix":
			if assigned {
				args = args[1:]
				continue
			}
			if len(args) < 2 {
				return ambiguous()
			}
			args = args[2:]
		default:
			return ambiguous()
		}
	}
	if len(args) > 0 && (args[0] == "@playwright/mcp" || strings.HasPrefix(args[0], "@playwright/mcp@") || args[0] == "playwright-mcp") {
		return args[1:], browserOwned
	}
	return nil, browserOther
}
