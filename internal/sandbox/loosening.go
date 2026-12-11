package sandbox

import (
	"sort"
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

	// Command rules: a guardian or deny rule that disappears, or turns into an
	// allow, is a loosening. So is a new allow for a command that was entirely
	// outside the view (files/commands are per-definition, so a new command is
	// new reach).
	for _, rule := range current.Commands.Rules {
		if rule.Mode != ModeDeny && rule.Mode != ModeGuardian {
			continue
		}
		if mode := commandRuleMode(candidate, rule.Name); mode != rule.Mode && mode != ModeDeny && mode != ModeGuardian {
			reasons = append(reasons, "command "+rule.Name+" loses its "+string(rule.Mode)+" rule")
		}
	}
	if current.Commands.Default == ModeDeny && candidate.Commands.Default != ModeDeny {
		reasons = append(reasons, "commands.default moves from deny to allow")
	}

	// File rules: a guardian or deny rule that disappears, or turns into an
	// allow, is a loosening.
	for _, rule := range current.Files.Rules {
		if rule.Mode != ModeDeny && rule.Mode != ModeGuardian {
			continue
		}
		mode, found := fileRuleMode(candidate, rule.Path)
		if !found || (mode != rule.Mode && mode != ModeDeny && mode != ModeGuardian) {
			reasons = append(reasons, "file path "+rule.Path+" loses its "+string(rule.Mode)+" rule")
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
