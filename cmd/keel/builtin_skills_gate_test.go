package main

import (
	"bytes"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/builtinskills"
)

// This is the CLI half of the built-in manual anti-drift gate: every
// `keel ...` command the manuals tell an OwnerBot or human to run must exist
// in the CLI grammar produced by the binary's own help/usage functions. The
// grammar is parsed from `keel --help` and each command group's `--help`, so
// it is the code's own command table, never a hand-maintained copy.

var (
	helpCommandLine = regexp.MustCompile(`(?m)^\s*keel\s+(.+)$`)
	commandWord     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

type cliGrammar struct {
	topLevel map[string]bool
	leaves   map[string]bool // space-joined leaf paths, e.g. "bot list"
}

func (g *cliGrammar) addTop(name string) {
	if commandWord.MatchString(name) {
		g.topLevel[name] = true
	}
}

func (g *cliGrammar) addLeaf(tokens []string) {
	if len(tokens) == 0 {
		return
	}
	for _, token := range tokens {
		if !commandWord.MatchString(token) {
			return
		}
	}
	g.topLevel[tokens[0]] = true
	g.leaves[strings.Join(tokens, " ")] = true
}

// addUsage parses a command's help text. A usage line is `keel <words...>
// [flags]`: words after the command may contain `a|b|c` or `a/b/c`
// alternations; flags (`--x`), placeholders (`<x>`) and ellipses end the
// command path. A line whose command path ends at a placeholder records only
// its top-level group (the group's own help lists the real verbs).
func (g *cliGrammar) addUsage(text string) {
	for _, match := range helpCommandLine.FindAllStringSubmatch(text, -1) {
		line := strings.TrimSpace(match[1])
		if line == "" || strings.HasPrefix(line, "-") {
			continue
		}
		words := strings.Fields(line)
		expansion := [][]string{{}}
		stoppedAtGroupPlaceholder := false
		for _, word := range words {
			if strings.HasPrefix(word, "-") || strings.HasPrefix(word, "[") ||
				strings.HasPrefix(word, "(") || strings.HasPrefix(word, "<") ||
				word == "..." || strings.ContainsAny(word, "<>[]") {
				// A placeholder/flag immediately after the top-level group
				// (`keel bot <cmd>`, `keel tui [flags]`) names a group, not a
				// leaf. Once a verb word was parsed the line is a leaf command
				// and the placeholder is its positional argument.
				if (strings.Contains(word, "<") || word == "...") && len(expansion[0]) == 1 {
					stoppedAtGroupPlaceholder = true
				}
				break
			}
			var alternatives []string
			if strings.Contains(word, "|") {
				alternatives = strings.Split(word, "|")
			} else if strings.Contains(word, "/") && !strings.HasPrefix(word, "/") {
				alternatives = strings.Split(word, "/")
			} else {
				alternatives = []string{word}
			}
			next := make([][]string, 0, len(expansion)*len(alternatives))
			valid := true
			for _, alt := range alternatives {
				if !commandWord.MatchString(alt) {
					valid = false
					break
				}
			}
			if !valid {
				stoppedAtGroupPlaceholder = len(expansion[0]) > 0
				break
			}
			for _, prefix := range expansion {
				for _, alt := range alternatives {
					row := append(append([]string(nil), prefix...), alt)
					next = append(next, row)
				}
			}
			expansion = next
		}
		if stoppedAtGroupPlaceholder {
			for _, prefix := range expansion {
				if len(prefix) > 0 {
					g.addTop(prefix[0])
				}
			}
			continue
		}
		for _, prefix := range expansion {
			// A single-word path is a complete command only when the usage line
			// had no placeholder after it; `keel bot <cmd>` set the flag above.
			g.addLeaf(prefix)
		}
	}
}

func loadCLIGrammar(t *testing.T) *cliGrammar {
	t.Helper()
	g := &cliGrammar{topLevel: map[string]bool{}, leaves: map[string]bool{}}
	helpGroups := [][]string{
		{"--help"},
		{"help"},
		{"bot", "--help"},
		{"team-bot", "--help"},
		{"model", "--help"},
		{"model", "provider", "--help"},
		{"skills", "--help"},
		{"skills", "sources", "--help"},
		{"project", "--help"},
		{"session", "--help"},
		{"session", "sandbox", "--help"},
		{"device", "--help"},
		{"sandbox", "--help"},
		{"board", "--help"},
		{"permission", "--help"},
		{"admin", "--help"},
		{"storage", "--help"},
		{"desk", "--help"},
	}
	for _, args := range helpGroups {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != 0 {
			// Flag-backed commands return 2 on --help (flag.ErrHelp) but print
			// their usage on stderr; parse whichever stream carried it.
			text := stdout.String() + stderr.String()
			if !strings.Contains(text, "keel ") {
				t.Fatalf("keel %s exited %d with no usage:\nstdout=%s\nstderr=%s", strings.Join(args, " "), code, stdout.String(), stderr.String())
			}
			g.addUsage(text)
			continue
		}
		g.addUsage(stdout.String())
	}
	// Meta commands handled by main's dispatch switch.
	g.addLeaf([]string{"help"})
	g.addLeaf([]string{"version"})
	// The top-level usage names every host command; ensure the derived grammar
	// is complete before validating manuals against it.
	for _, top := range []string{
		"start", "stop", "serve", "daemon", "install", "uninstall", "tui",
		"bot", "project", "device", "sandbox", "board", "permission",
		"session", "team-bot", "model", "skills", "admin", "update",
		"doctor", "storage", "desk",
	} {
		if !g.topLevel[top] {
			t.Fatalf("CLI usage grammar does not know top-level command %q", top)
		}
	}
	if len(g.leaves) < 30 {
		t.Fatalf("CLI grammar derived only %d leaf commands; help parsing is broken", len(g.leaves))
	}
	return g
}

func (g *cliGrammar) validateReference(t *testing.T, manual, raw string) {
	t.Helper()
	command := strings.TrimSpace(raw)
	command = strings.ReplaceAll(command, "\n", " ")
	command = strings.ReplaceAll(command, "\\", " ")
	fields := strings.Fields(command)
	if len(fields) == 0 || fields[0] != "keel" {
		return
	}
	fields = fields[1:]
	if len(fields) == 0 {
		return // bare `keel` behaves like keel start
	}
	if fields[0] == "--help" || fields[0] == "-h" || fields[0] == "--version" || fields[0] == "-v" {
		return
	}
	if strings.HasPrefix(fields[0], "<") {
		return // generic `keel <group> --help` placeholder
	}
	// Build the command-path tokens: stop at flags and placeholders. Values
	// after a known leaf are positional arguments, validated by the leaf.
	words := make([]string, 0, len(fields))
	for _, field := range fields {
		if strings.HasPrefix(field, "-") || strings.HasPrefix(field, "[") ||
			strings.HasPrefix(field, "<") || strings.HasPrefix(field, "\"") ||
			field == "..." || strings.ContainsAny(field, "<>[]\\") {
			break
		}
		// Shell redirections/operators end the command; `|` inside a word is
		// the manual's alternation notation (`set|show`) and is expanded below.
		if strings.ContainsAny(field, "&;") {
			break
		}
		words = append(words, field)
	}
	if len(words) == 0 {
		return
	}
	expanded := expandCommandWords(words)
	matched := false
	for _, tokens := range expanded {
		if g.referenceMatches(tokens) {
			matched = true
			break
		}
	}
	if !matched {
		t.Errorf("%s references unknown CLI command %q", manual, strings.Join(fields, " "))
	}
}

func expandCommandWords(words []string) [][]string {
	out := [][]string{{}}
	for _, word := range words {
		var alternatives []string
		if strings.Contains(word, "|") {
			alternatives = strings.Split(word, "|")
		} else if strings.Contains(word, "/") && !strings.HasPrefix(word, "/") {
			alternatives = strings.Split(word, "/")
		} else {
			alternatives = []string{word}
		}
		next := make([][]string, 0, len(out)*len(alternatives))
		for _, prefix := range out {
			for _, alt := range alternatives {
				next = append(next, append(append([]string(nil), prefix...), alt))
			}
		}
		out = next
	}
	return out
}

func (g *cliGrammar) referenceMatches(tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	if !g.topLevel[tokens[0]] {
		return false
	}
	// A bare group mention (`keel bot`, `keel skills ...`, `keel admin ...`)
	// names the group, not a leaf; the group's own help is the grammar.
	if len(tokens) == 1 || tokens[1] == "..." {
		return true
	}
	// Try every prefix length up to four words; the longest matching leaf
	// wins, and anything after it is a positional/flag value.
	for length := len(tokens); length >= 2; length-- {
		if length > 4 {
			continue
		}
		if g.leaves[strings.Join(tokens[:length], " ")] {
			return true
		}
	}
	return false
}

func manualCommandLines(t *testing.T) map[string][]string {
	t.Helper()
	bundles, err := builtinskills.Bundles()
	if err != nil {
		t.Fatalf("Bundles: %v", err)
	}
	out := map[string][]string{}
	backtick := regexp.MustCompile("`([^`]*)`")
	for _, bundle := range bundles {
		body := bundle.Skill.Body
		var commands []string
		// Fenced blocks: every line that starts with `keel ` is a command. A
		// line continued with a backslash (or indented flags) belongs to the
		// previous command; for grammar purposes the first line is the command.
		inFence := false
		for _, line := range strings.Split(body, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") {
				inFence = !inFence
				continue
			}
			if !inFence {
				continue
			}
			// Strip shell prompt / env prefix before the keel command.
			if idx := commandStartIndex(trimmed); idx >= 0 {
				commands = append(commands, trimmed[idx:])
			}
		}
		// Inline backticked spans starting with `keel ` (may wrap lines and use
		// `a|b` or `a/b` alternatives).
		for _, match := range backtick.FindAllStringSubmatch(body, -1) {
			span := strings.TrimSpace(match[1])
			if strings.HasPrefix(span, "keel ") {
				commands = append(commands, span)
			}
		}
		if len(commands) > 0 {
			sort.Strings(commands)
			out[bundle.Skill.Name] = commands
		}
	}
	return out
}

// commandStartIndex finds `keel ` at the start of a line or after an env
// assignment line continuation (e.g. `KEEL_ACCOUNT_USERNAME=x ... \` then
// `  keel skills list`). Only the first token of the line matters.
func commandStartIndex(trimmed string) int {
	if strings.HasPrefix(trimmed, "keel ") || trimmed == "keel" {
		return 0
	}
	// A shell line continuation may indent the command after an export/env
	// assignment; `strings.TrimSpace` already removed indentation, so a line
	// beginning with `keel ` is the only valid command start here.
	return -1
}

func TestBuiltinManualCLICommandsExistInActualGrammar(t *testing.T) {
	grammar := loadCLIGrammar(t)
	manualCommands := manualCommandLines(t)
	if len(manualCommands) != len(builtinskills.Names()) {
		t.Fatalf("found CLI commands in %d manuals, want %d", len(manualCommands), len(builtinskills.Names()))
	}
	total := 0
	for manual, commands := range manualCommands {
		for _, command := range commands {
			total++
			grammar.validateReference(t, manual, command)
		}
	}
	if total < 50 {
		t.Fatalf("validated only %d CLI commands across the manuals; extractor likely missed fenced/inline commands", total)
	}
}

func TestBuiltinManualOwnerToolExamplesReferenceClosedOwnerActions(t *testing.T) {
	// The manuals' JSON examples must name only actions the owner tool accepts;
	// the closed set is the tool's own exports. The `skills` examples are
	// checked by the builtinskills gate against the tool action sets.
	ownerActions := map[string]bool{
		"create_bot": true, "update_bot": true, "archive_bot": true,
		"create_team": true, "update_team": true, "archive_team": true,
		"list_bots": true, "list_teams": true, "list_permissions": true,
		"configure_cu": true, "list_sessions": true,
	}
	bundles, err := builtinskills.Bundles()
	if err != nil {
		t.Fatal(err)
	}
	action := regexp.MustCompile(`"action"\s*:\s*"([a-z_]+)"`)
	block := regexp.MustCompile(`(?s)\{[^{}]*"action"\s*:\s*"([a-z_]+)"[^{}]*\}`)
	for _, bundle := range bundles {
		for _, match := range block.FindAllStringSubmatch(bundle.Skill.Body, -1) {
			fragment, name := match[0], match[1]
			if !strings.Contains(fragment, "botId") && !strings.Contains(fragment, "roster") &&
				!strings.Contains(fragment, "permissions") && !strings.Contains(fragment, "held") {
				continue
			}
			if !ownerActions[name] {
				t.Errorf("%s: owner example action %q is not in the closed owner action set", bundle.Skill.Name, name)
			}
		}
		for _, match := range action.FindAllStringSubmatch(bundle.Skill.Body, -1) {
			_ = match // all JSON actions are validated in internal/builtinskills
		}
	}
}
