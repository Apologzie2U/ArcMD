package cli

import (
	"fmt"
	"strconv"
	"strings"
)

// kvArgs holds the parsed Obsidian-style key=value parameters, bare/dashed
// boolean flags, and positional fallback arguments for a CLI invocation.
type kvArgs struct {
	Params     map[string]string
	Flags      map[string]bool
	Positional []string
	Help       bool
	JSON       bool
	DryRun     bool
}

func (a *kvArgs) get(key string) string {
	if a == nil {
		return ""
	}
	return a.Params[key]
}

func (a *kvArgs) hasParam(key string) bool {
	if a == nil {
		return false
	}
	_, ok := a.Params[key]
	return ok
}

func (a *kvArgs) flag(name string) bool {
	if a == nil {
		return false
	}
	return a.Flags[name]
}

func (a *kvArgs) getInt(key string, def int) (int, error) {
	raw, ok := a.Params[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s=%q", key, raw)
	}
	return n, nil
}

// extractLeadingSpace inspects args for a leading Obsidian-style space prefix
// such as `space="Work"`, `vault=Personal`, or `--space=Work` before the
// command name. It leaves args untouched when there is no following command so
// plain file paths still open the desktop GUI app.
func extractLeadingSpace(args []string) (string, []string) {
	if len(args) < 2 {
		return "", args
	}
	first := args[0]
	if k, v, ok := splitLeadingSpaceKV(first); ok && k != "" {
		return v, args[1:]
	}
	// Support `--space Work <cmd>` / `-space Work <cmd>` when followed by a command.
	if len(args) >= 3 && (first == "--space" || first == "-space" || first == "--vault" || first == "-vault") {
		return args[1], args[2:]
	}
	return "", args
}

func splitLeadingSpaceKV(tok string) (key, val string, ok bool) {
	trimmed := tok
	if strings.HasPrefix(trimmed, "--") {
		trimmed = trimmed[2:]
	} else if strings.HasPrefix(trimmed, "-") {
		trimmed = trimmed[1:]
	}
	k, v, hasEq := strings.Cut(trimmed, "=")
	if !hasEq {
		return "", "", false
	}
	kl := strings.ToLower(strings.TrimSpace(k))
	if kl == "space" || kl == "vault" {
		return kl, v, true
	}
	return "", "", false
}

// parseKVArgs parses Obsidian-style arguments (`key=value`, bare boolean flags
// like `open`/`counts`/`todo`/`done`/`json`, Unix `-flag`/`--flag` aliases,
// `format=json`, `-h`/`--help`, and positional shortcuts) according to spec.
func parseKVArgs(spec *CommandSpec, args []string) (*kvArgs, error) {
	out := &kvArgs{
		Params: make(map[string]string),
		Flags:  make(map[string]bool),
	}

	paramLookup := map[string]string{
		"space": "space",
		"vault": "space",
	}
	hasFormatParam := false
	if spec != nil {
		for _, p := range spec.Params {
			canon := strings.ToLower(p.Name)
			paramLookup[canon] = p.Name
			if canon == "format" {
				hasFormatParam = true
			}
			for _, al := range p.Aliases {
				paramLookup[strings.ToLower(al)] = p.Name
			}
		}
	}

	flagLookup := map[string]string{
		"json":    "json",
		"dry-run": "dry-run",
		"dryrun":  "dry-run",
	}
	setFlag := func(canon string, val bool) {
		out.Flags[canon] = val
		switch canon {
		case "json":
			out.JSON = val
		case "dry-run":
			out.DryRun = val
		}
	}
	if spec != nil {
		for _, f := range spec.Flags {
			flagLookup[strings.ToLower(f.Name)] = f.Name
			for _, al := range f.Aliases {
				flagLookup[strings.ToLower(al)] = f.Name
			}
		}
	}

	posAllowed := spec != nil && len(spec.Positional) > 0

	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			out.Positional = append(out.Positional, args[i+1:]...)
			break
		}
		if tok == "-h" || tok == "--help" {
			out.Help = true
			continue
		}

		// Dashed flags / options: --flag, -flag, --key=val, -key=val, --key val.
		if strings.HasPrefix(tok, "-") && len(tok) > 1 {
			body := strings.TrimLeft(tok, "-")
			if body == "" {
				out.Positional = append(out.Positional, tok)
				continue
			}
			if k, v, hasEq := strings.Cut(body, "="); hasEq {
				kl := strings.ToLower(k)
				if canon, ok := flagLookup[kl]; ok {
					b, err := parseBoolToken(v)
					if err != nil {
						return nil, fmt.Errorf("invalid boolean for %s=%q", k, v)
					}
					setFlag(canon, b)
					continue
				}
				if canon, ok := paramLookup[kl]; ok {
					out.Params[canon] = v
					if !hasFormatParam && kl == "format" && strings.EqualFold(v, "json") {
						out.JSON = true
					}
					continue
				}
				if kl == "format" && !hasFormatParam {
					if err := applyOutputFormat(out, v); err != nil {
						return nil, err
					}
					continue
				}
				return nil, fmt.Errorf("unknown flag %q", tok)
			}

			kl := strings.ToLower(body)
			if canon, ok := flagLookup[kl]; ok {
				setFlag(canon, true)
				continue
			}
			if canon, ok := paramLookup[kl]; ok {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("missing value for %s", tok)
				}
				i++
				out.Params[canon] = args[i]
				continue
			}
			if kl == "format" && !hasFormatParam {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("missing value for %s", tok)
				}
				i++
				if err := applyOutputFormat(out, args[i]); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("unknown flag %q", tok)
		}

		// Obsidian-style key=value (without leading dash).
		if k, v, hasEq := strings.Cut(tok, "="); hasEq && k != "" {
			kl := strings.ToLower(k)
			if canon, ok := paramLookup[kl]; ok {
				out.Params[canon] = v
				continue
			}
			if canon, ok := flagLookup[kl]; ok {
				if b, err := parseBoolToken(v); err == nil {
					setFlag(canon, b)
					continue
				}
			}
			if kl == "format" && !hasFormatParam {
				if err := applyOutputFormat(out, v); err != nil {
					return nil, err
				}
				continue
			}
			if posAllowed {
				out.Positional = append(out.Positional, tok)
				continue
			}
			return nil, fmt.Errorf("unknown parameter %q", k)
		}

		// Bare boolean flag (Obsidian style: `open`, `counts`, `todo`, `done`, `json`, ...).
		kl := strings.ToLower(tok)
		if canon, ok := flagLookup[kl]; ok {
			setFlag(canon, true)
			continue
		}

		out.Positional = append(out.Positional, tok)
	}

	// Map positional shortcuts into unset spec.Positional slots.
	if spec != nil && len(spec.Positional) > 0 && len(out.Positional) > 0 {
		posIdx := 0
		for slotIdx, slotName := range spec.Positional {
			if posIdx >= len(out.Positional) {
				break
			}
			if _, alreadySet := out.Params[slotName]; alreadySet {
				continue
			}
			// If this is the last positional slot and multiple trailing words
			// remain, join them with a space so e.g. `arcmd search hello world`
			// or `arcmd daily:append Buy milk` works naturally.
			if slotIdx == len(spec.Positional)-1 && posIdx < len(out.Positional)-1 {
				out.Params[slotName] = strings.Join(out.Positional[posIdx:], " ")
				posIdx = len(out.Positional)
			} else {
				out.Params[slotName] = out.Positional[posIdx]
				posIdx++
			}
		}
		out.Positional = out.Positional[posIdx:]
	}

	return out, nil
}

func applyOutputFormat(out *kvArgs, v string) error {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "json":
		out.JSON = true
		return nil
	case "text", "table", "human", "plain", "":
		out.JSON = false
		return nil
	default:
		return fmt.Errorf("unknown format %q (use json or text)", v)
	}
}

func parseBoolToken(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	default:
		return false, fmt.Errorf("not a boolean: %q", v)
	}
}

// unescapeContent interprets \n, \t, \r, and \\ escape sequences in inline
// `content=...` values (matching Obsidian CLI conventions).
func unescapeContent(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case 'r':
				b.WriteByte('\r')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
