package sandbox

import (
	"sort"
	"strconv"
	"strings"
)

// loosening.go answers one question for Update: does the proposed definition
// grant strictly more than the current one? Every answer here is a reason string
// the refusal and the audit row quote; an empty answer means the update is
// neutral or narrowing and needs no approval.
//
// The comparison is deliberately conservative (it may report a loosening for a
// reorganisation that would have been equivalent), but it must never miss one:
// a missed type is a silent self-elevation.

// DescribeLoosening lists the ways candidate grants more than current. The list
// is sorted so the refusal message and audit row are deterministic.
func DescribeLoosening(current, candidate Definition) []string {
	var reasons []string

	// Command rules. The comparison is per-command and symmetric across all
	// three modes: any move to a weaker mode is a loosening, whether the weak
	// state comes from a rule or from the default. A command that was outside
	// the view and is now allowed is the same event with an empty "before".
	for _, name := range unionCommandNames(current, candidate) {
		before, after := effectiveCommandMode(current, name), effectiveCommandMode(candidate, name)
		if commandModeRank(after) > commandModeRank(before) {
			reasons = append(reasons, "command "+name+" moves from "+modeLabel(before)+" to "+modeLabel(after))
		}
		beforeExec, afterExec := commandExecutable(current, name), commandExecutable(candidate, name)
		if afterExec != "" && afterExec != beforeExec {
			reasons = append(reasons, "command "+name+" maps a host executable")
		}
	}
	if current.Commands.Default == ModeDeny && candidate.Commands.Default != ModeDeny {
		reasons = append(reasons, "commands.default moves from deny to allow")
	}
	// Blacklist mode itself exposes the whole registry minus denials, so a
	// definition that switches to it (or adds the acknowledgement while already
	// blacklisted) is only a loosening when the command set actually grows.
	if current.Commands.Default != ModeDeny && candidate.Commands.Default != ModeDeny {
		before := len(commandViewOf(current))
		after := len(commandViewOf(candidate))
		if after > before {
			reasons = append(reasons, "the blacklist command view grows from "+itoa(before)+" to "+itoa(after)+" commands")
		}
	}

	// File rules: the same symmetric comparison. Under a denying default, a NEW
	// allow rule for a path that was previously denied is as much a loosening as
	// removing a deny rule; deny->guardian is weaker because the guardian can
	// approve a later read.
	for _, target := range unionFilePaths(current, candidate) {
		before, after := effectiveFileMode(current, target), effectiveFileMode(candidate, target)
		if fileModeRank(after) > fileModeRank(before) {
			reasons = append(reasons, "file path "+target+" moves from "+modeLabel(before)+" to "+modeLabel(after))
		}
	}
	if current.Files.Default == ModeDeny && candidate.Files.Default != ModeDeny {
		reasons = append(reasons, "files.default moves from deny to allow")
	}

	// Devices: a new mount, or a mount point that changes host directory, is new
	// reach. A read-only flag change is impossible here (validation refuses it).
	for _, mount := range candidate.Mounts {
		previous, found := mountForPoint(current, mount.Point)
		switch {
		case !found:
			reasons = append(reasons, "a new device "+mount.Point+" is mounted")
		case previous.HostPath != mount.HostPath:
			reasons = append(reasons, "device "+mount.Point+" moves to a different host directory")
		}
	}

	// Aliases create extra reach; a new alias is a loosening even when the
	// underlying allow rule already existed.
	for _, rule := range candidate.Files.Rules {
		if rule.Alias == "" || rule.Mode != ModeAllow {
			continue
		}
		if !hasAlias(current, rule.Path, rule.Alias) {
			reasons = append(reasons, "a new device alias "+rule.Alias+" is exposed")
		}
	}

	if len(reasons) == 0 {
		return nil
	}
	sort.Strings(reasons)
	return reasons
}

func commandRuleMode(def Definition, name string) RuleMode {
	for _, rule := range def.Commands.Rules {
		if rule.Name == name {
			return rule.Mode
		}
	}
	return ""
}

func commandExecutable(def Definition, name string) string {
	for _, rule := range def.Commands.Rules {
		if rule.Name == name {
			return rule.Executable
		}
	}
	return ""
}

func fileRuleMode(def Definition, path string) (RuleMode, bool) {
	policyPath := cleanRulePath(path)
	for _, rule := range def.Files.Rules {
		if cleanRulePath(rule.Path) == policyPath {
			return rule.Mode, true
		}
	}
	return "", false
}

func mountForPoint(def Definition, point string) (Mount, bool) {
	for _, mount := range def.Mounts {
		if mount.Point == point {
			return mount, true
		}
	}
	return Mount{}, false
}

func hasAlias(def Definition, path, alias string) bool {
	policyPath := cleanRulePath(path)
	for _, rule := range def.Files.Rules {
		if cleanRulePath(rule.Path) == policyPath && rule.Alias == alias {
			return true
		}
	}
	return false
}

func cleanRulePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	trimmed := strings.TrimPrefix(value, "/")
	return trimmed
}

// commandModeRank orders the modes by how much they grant. The surprising entry
// is "" (a whitelist command with no rule, i.e. outside the view): it ranks with
// deny, because a deny rule in a blacklist is the only thing standing between a
// command and the whole registry. Ranking "" below deny would report "adding a
// deny rule" as a loosening.
func commandModeRank(mode RuleMode) int {
	switch mode {
	case "", ModeDeny:
		return 0
	case ModeGuardian:
		return 1
	case ModeAllow:
		return 2
	}
	return 0
}

// fileModeRank orders file modes. effectiveFileMode always folds in the default,
// so the value is never "".
func fileModeRank(mode RuleMode) int {
	switch mode {
	case ModeDeny:
		return 0
	case ModeGuardian:
		return 1
	case ModeAllow:
		return 2
	}
	return 0
}

func modeLabel(mode RuleMode) string {
	if mode == "" {
		return "no rule"
	}
	return string(mode)
}

// effectiveCommandMode is the mode that governs name in def: the most specific
// rule, else the default. Under a whitelist a command with no rule does not
// exist; under a blacklist it is allowed. Neither is a deny: a deny rule is an
// explicit refusal that a blacklist default would otherwise allow, so it must
// never be "weaker" than the surrounding default.
func effectiveCommandMode(def Definition, name string) RuleMode {
	if mode := commandRuleMode(def, name); mode != "" {
		return mode
	}
	if def.Commands.Default == ModeDeny {
		return ""
	}
	return ModeAllow
}

// effectiveFileMode is the mode that governs a path under a mount: a matching
// rule, else the default.
func effectiveFileMode(def Definition, path string) RuleMode {
	if mode, ok := fileRuleMode(def, path); ok {
		return mode
	}
	return def.Files.Default
}

// commandViewOf counts the names the definition's command view keeps (for the
// blacklist growth comparison).
func commandViewOf(def Definition) []string {
	return def.commandView(commandCatalogFor(def))
}

func commandCatalogFor(def Definition) []string {
	catalog := make([]string, 0, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		catalog = append(catalog, rule.Name)
	}
	return catalog
}

func itoa(value int) string { return strconv.Itoa(value) }

// unionCommandNames is every command name either definition names.
func unionCommandNames(a, b Definition) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(a.Commands.Rules)+len(b.Commands.Rules))
	add := func(rules []CommandRule) {
		for _, rule := range rules {
			if !seen[rule.Name] {
				seen[rule.Name] = true
				out = append(out, rule.Name)
			}
		}
	}
	add(a.Commands.Rules)
	add(b.Commands.Rules)
	return out
}

// unionFilePaths is every rule path either definition names.
func unionFilePaths(a, b Definition) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(a.Files.Rules)+len(b.Files.Rules))
	add := func(rules []FileRule) {
		for _, rule := range rules {
			clean := strings.TrimSpace(rule.Path)
			if clean != "" && !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
		}
	}
	add(a.Files.Rules)
	add(b.Files.Rules)
	return out
}

// DescribeProtections lists the explicit rules a definition relies on to
// withhold something: guardian and deny rules, by name. They are the parts an
// owner must not be able to shed by deleting the definition. The default mode is
// deliberately NOT listed (see the comment in the body).
func DescribeProtections(def Definition) []string {
	var out []string
	for _, rule := range def.Commands.Rules {
		if rule.Mode == ModeDeny || rule.Mode == ModeGuardian {
			out = append(out, "command "+rule.Name+" is "+string(rule.Mode))
		}
	}
	for _, rule := range def.Files.Rules {
		if rule.Mode == ModeDeny || rule.Mode == ModeGuardian {
			out = append(out, "file path "+rule.Path+" is "+string(rule.Mode))
		}
	}
	// The deny DEFAULT is not a protection by itself. Wide defaults are how every
	// ordinary sandbox is spelled (`commands.default=deny` plus allow rules, or
	// `files.default=allow`), so treating the default as protected would make
	// delete unreachable for every standard sandbox while protecting nothing
	// specific: the default carries no named subject that a recreate could shed.
	// What a delete can actually strip is a named rule; those are counted above.
	// (The recreate gate below covers the one default-shaped hole: a recreate
	// whose DEFAULT is weaker than the deleted definition's explicit rules.)
	sort.Strings(out)
	return out
}
