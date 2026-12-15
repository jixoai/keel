package sandbox

import (
	"path"
	"strings"

	"github.com/jixoai/keel/internal/bashbridge"
)

// scratchRoots are the only writable roots inside a sandbox run: the run's
// throwaway workspace and /tmp. Neither is captured; nothing survives the run.
var scratchRoots = []string{"/workspace", "/tmp"}

// layoutRoots are the gbash sandbox layout paths: always readable, never a
// device (they hold the virtual command stubs, not host content).
var layoutRoots = []string{"/bin", "/usr/bin"}

// fileDecision is the rule evaluator's answer for one path action.
type fileDecision struct {
	allowed  bool
	guardian bool
	code     string
	reason   string
	// rule is the guardian path prefix that matched, for the decision request.
	rule string
}

// decideFile evaluates one file action against the rule language (design §5):
// deny beats guardian beats allow; a write-class action on a read-only device is
// always denied; a path outside every device is denied. Aliases are materialized
// as additional read-only mounts before this runs, so they follow the same
// default-allow path as any other device — but every alias path is translated
// back to the subtree it exposes before the rules match, so a deny or guardian
// rule on the source subtree still applies at the alias path. (Create-time
// validation additionally refuses an alias that overlaps a protected subtree;
// this translation is the second line of defence and covers definitions that
// become reachable through any future rule form.)
func (d Definition) decideFile(action bashbridge.PathAction, target string) fileDecision {
	target = path.Clean(target)
	if isWriteAction(action) {
		if underAny(target, scratchRoots) {
			return fileDecision{allowed: true}
		}
		if _, ok := d.mountFor(target); ok {
			return fileDecision{code: DenialReadOnlyMount, reason: "the device is read-only; a sandbox run cannot write host content"}
		}
		return fileDecision{code: DenialOutsideMounts, reason: "writes are only allowed under /workspace and /tmp"}
	}
	if _, ok := d.mountFor(target); ok {
		rulePath := target
		if source, aliased := d.aliasSourceFor(target); aliased {
			rulePath = source
		}
		for _, denied := range d.denyPaths() {
			if pathWithinPath(rulePath, denied) {
				return fileDecision{code: DenialFileRule, reason: "denied by the file rule at " + denied}
			}
		}
		for _, guarded := range d.guardianPaths() {
			if pathWithinPath(rulePath, guarded) {
				return fileDecision{guardian: true, rule: guarded}
			}
		}
		for _, allowed := range d.allowPaths() {
			if pathWithinPath(rulePath, allowed) {
				return fileDecision{allowed: true}
			}
		}
		if d.Files.Default == ModeDeny {
			return fileDecision{code: DenialFileRule, reason: "no file rule allows this path (files.default is deny)"}
		}
		return fileDecision{allowed: true}
	}
	if underAny(target, scratchRoots) || underAny(target, layoutRoots) {
		return fileDecision{allowed: true}
	}
	// Stat/read of "/" and of the ancestors of a device must work so the shell
	// can resolve the mount itself; the mount's own contents are gated above.
	if isAncestorOfMount(target, d.effectiveMounts()) {
		return fileDecision{allowed: true}
	}
	return fileDecision{code: DenialOutsideMounts, reason: "the path is not inside a sandbox device"}
}

// aliasSourceFor translates a path under an alias mount to the path it exposes.
// The alias mount point is replaced by the allow rule's source path, so the
// source subtree's rules (guardian, deny) decide the alias request too.
//
// A declared mount always wins: an alias whose point is an ancestor of a
// declared mount (create now refuses this shape) must not translate a path
// inside that mount, or a guardian/deny rule on the declared path would be
// skipped and the declared rule would never match.
func (d Definition) aliasSourceFor(target string) (string, bool) {
	target = path.Clean(target)
	if _, declared := d.declaredMountFor(target); declared {
		return "", false
	}
	for _, rule := range d.Files.Rules {
		if rule.Alias == "" || rule.Mode != ModeAllow {
			continue
		}
		alias := path.Clean(rule.Alias)
		ruleRoot := path.Clean(rule.Path)
		if target == alias {
			return ruleRoot, true
		}
		if strings.HasPrefix(target, alias+"/") {
			rest := strings.TrimPrefix(target, alias)
			return path.Clean(ruleRoot + rest), true
		}
	}
	return "", false
}

// effectiveMounts is the device set a run actually mounts: the declared mounts
// plus the alias mounts (read-only views of an allow rule's subtree).
func (d Definition) effectiveMounts() []Mount {
	extra := d.aliasMounts()
	out := make([]Mount, 0, len(d.Mounts)+len(extra))
	out = append(out, d.Mounts...)
	out = append(out, extra...)
	return out
}

func isWriteAction(action bashbridge.PathAction) bool {
	switch action {
	case bashbridge.PathWrite, bashbridge.PathMkdir, bashbridge.PathRemove, bashbridge.PathRename:
		return true
	}
	return false
}

func underAny(target string, roots []string) bool {
	for _, root := range roots {
		if pathWithinPath(target, root) {
			return true
		}
	}
	return false
}

func pathWithinPath(candidate, root string) bool {
	candidate = path.Clean(candidate)
	root = path.Clean(root)
	return candidate == root || strings.HasPrefix(candidate, root+"/")
}

func isAncestorOfMount(target string, mounts []Mount) bool {
	target = path.Clean(target)
	for _, mount := range mounts {
		if mount.Point == target || strings.HasPrefix(mount.Point, target+"/") {
			return true
		}
	}
	return false
}
