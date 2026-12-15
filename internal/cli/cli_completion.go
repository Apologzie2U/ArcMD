package cli

import (
	"fmt"
	"io"
	"strings"
)

func runCompletionCommand(ctx cliExecContext) int {
	shell := strings.ToLower(strings.TrimSpace(ctx.kv.get("shell")))
	if shell == "" && len(ctx.kv.Positional) > 0 {
		shell = strings.ToLower(strings.TrimSpace(ctx.kv.Positional[0]))
	}
	switch shell {
	case "zsh":
		writeZshCompletion(ctx.stdout)
		return 0
	case "bash":
		writeBashCompletion(ctx.stdout)
		return 0
	case "fish":
		writeFishCompletion(ctx.stdout)
		return 0
	default:
		fmt.Fprintln(ctx.stderr, "usage: arcmd completion <zsh|bash|fish>")
		return 2
	}
}

func writeZshCompletion(w io.Writer) {
	cmds := allCommands()
	var b strings.Builder
	b.WriteString("#compdef arcmd\n")
	b.WriteString("# ArcMD CLI zsh completion (generated dynamically by `arcmd completion zsh`)\n\n")
	b.WriteString("_arcmd() {\n")
	b.WriteString("  local -a commands\n")
	b.WriteString("  commands=(\n")
	for _, cmd := range cmds {
		desc := escapeZshDesc(cmd.Summary)
		fmt.Fprintf(&b, "    '%s:%s'\n", escapeSingleQuote(cmd.Name), desc)
	}
	b.WriteString("  )\n\n")
	b.WriteString("  local cmd_idx=2\n")
	b.WriteString("  if [[ $words[2] == space=* || $words[2] == vault=* ]]; then\n")
	b.WriteString("    cmd_idx=3\n")
	b.WriteString("  fi\n\n")
	b.WriteString("  if (( CURRENT == cmd_idx )); then\n")
	b.WriteString("    _describe -t commands 'arcmd command' commands\n")
	b.WriteString("    return\n")
	b.WriteString("  fi\n\n")
	b.WriteString("  local cmd=$words[$cmd_idx]\n")
	b.WriteString("  local -a opts\n")
	b.WriteString("  case \"$cmd\" in\n")
	for _, cmd := range cmds {
		opts := commandCompletionWords(cmd)
		if len(opts) == 0 {
			continue
		}
		names := append([]string{cmd.Name}, cmd.Aliases...)
		fmt.Fprintf(&b, "    %s)\n", strings.Join(names, "|"))
		b.WriteString("      opts=(\n")
		for _, opt := range opts {
			fmt.Fprintf(&b, "        '%s:%s'\n", escapeSingleQuote(opt.word), escapeZshDesc(opt.desc))
		}
		b.WriteString("      )\n")
		b.WriteString("      _describe -t options 'parameter or flag' opts\n")
		b.WriteString("      ;;\n")
	}
	b.WriteString("  esac\n")
	b.WriteString("}\n\n")
	b.WriteString("compdef _arcmd arcmd\n")
	_, _ = io.WriteString(w, b.String())
}

func writeBashCompletion(w io.Writer) {
	cmds := allCommands()
	var cmdNames []string
	for _, cmd := range cmds {
		cmdNames = append(cmdNames, cmd.Name)
	}
	var b strings.Builder
	b.WriteString("# ArcMD CLI bash completion (generated dynamically by `arcmd completion bash`)\n\n")
	b.WriteString("_arcmd_completions() {\n")
	b.WriteString("  local cur cmd cmd_idx\n")
	b.WriteString("  cur=\"${COMP_WORDS[COMP_CWORD]}\"\n")
	b.WriteString("  cmd_idx=1\n")
	b.WriteString("  if [[ \"${COMP_WORDS[1]}\" == space=* || \"${COMP_WORDS[1]}\" == vault=* ]]; then\n")
	b.WriteString("    cmd_idx=2\n")
	b.WriteString("  fi\n\n")
	b.WriteString("  if [[ $COMP_CWORD -eq $cmd_idx ]]; then\n")
	fmt.Fprintf(&b, "    local commands=\"%s\"\n", strings.Join(cmdNames, " "))
	b.WriteString("    COMPREPLY=( $(compgen -W \"$commands\" -- \"$cur\") )\n")
	b.WriteString("    return 0\n")
	b.WriteString("  fi\n\n")
	b.WriteString("  cmd=\"${COMP_WORDS[$cmd_idx]}\"\n")
	b.WriteString("  local opts=\"\"\n")
	b.WriteString("  case \"$cmd\" in\n")
	for _, cmd := range cmds {
		opts := commandCompletionWords(cmd)
		if len(opts) == 0 {
			continue
		}
		var words []string
		for _, opt := range opts {
			words = append(words, opt.word)
		}
		names := append([]string{cmd.Name}, cmd.Aliases...)
		fmt.Fprintf(&b, "    %s) opts=\"%s\" ;;\n", strings.Join(names, "|"), strings.Join(words, " "))
	}
	b.WriteString("  esac\n")
	b.WriteString("  COMPREPLY=( $(compgen -W \"$opts\" -- \"$cur\") )\n")
	b.WriteString("}\n\n")
	b.WriteString("complete -o default -F _arcmd_completions arcmd\n")
	_, _ = io.WriteString(w, b.String())
}

func writeFishCompletion(w io.Writer) {
	cmds := allCommands()
	var b strings.Builder
	b.WriteString("# ArcMD CLI fish completion (generated dynamically by `arcmd completion fish`)\n\n")
	b.WriteString("function __arcmd_cmd\n")
	b.WriteString("  set -l tokens (commandline -opc)\n")
	b.WriteString("  set -e tokens[1]\n")
	b.WriteString("  if test (count $tokens) -ge 1; and string match -qr '^(space|vault)=' -- $tokens[1]\n")
	b.WriteString("    set -e tokens[1]\n")
	b.WriteString("  end\n")
	b.WriteString("  if test (count $tokens) -ge 1\n")
	b.WriteString("    echo $tokens[1]\n")
	b.WriteString("  end\n")
	b.WriteString("end\n\n")
	b.WriteString("function __arcmd_needs_cmd\n")
	b.WriteString("  test -z (__arcmd_cmd)\n")
	b.WriteString("end\n\n")
	for _, cmd := range cmds {
		fmt.Fprintf(&b, "complete -c arcmd -f -n '__arcmd_needs_cmd' -a '%s' -d '%s'\n",
			escapeSingleQuote(cmd.Name), escapeSingleQuote(cmd.Summary))
	}
	b.WriteByte('\n')
	for _, cmd := range cmds {
		opts := commandCompletionWords(cmd)
		if len(opts) == 0 {
			continue
		}
		cond := fmt.Sprintf("test (__arcmd_cmd) = '%s'", escapeSingleQuote(cmd.Name))
		for _, opt := range opts {
			fmt.Fprintf(&b, "complete -c arcmd -f -n \"%s\" -a '%s' -d '%s'\n",
				cond, escapeSingleQuote(opt.word), escapeSingleQuote(opt.desc))
		}
	}
	_, _ = io.WriteString(w, b.String())
}

type completionOption struct {
	word string
	desc string
}

func commandCompletionWords(cmd CommandSpec) []completionOption {
	var out []completionOption
	seen := map[string]bool{}
	add := func(word, desc string) {
		if seen[word] {
			return
		}
		seen[word] = true
		out = append(out, completionOption{word: word, desc: desc})
	}
	for _, p := range cmd.Params {
		add(p.Name+"=", p.Description)
		for _, val := range p.Values {
			add(p.Name+"="+val, p.Description)
		}
	}
	if !cmd.NoSpaceHint {
		add("space=", "Target Space name or ID")
	}
	for _, f := range cmd.Flags {
		add(f.Name, f.Description)
	}
	add("json", "Output structured JSON")
	add("format=json", "Output structured JSON")
	add("--dry-run", "Preview action without applying changes")
	add("--help", "Show help for "+cmd.Name)
	return out
}

func escapeSingleQuote(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}

func escapeZshDesc(s string) string {
	s = strings.ReplaceAll(s, "'", `'\''`)
	s = strings.ReplaceAll(s, ":", `\:`)
	return s
}
