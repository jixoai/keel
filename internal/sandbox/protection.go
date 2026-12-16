package sandbox

import (
	"context"
	"path"
	"path/filepath"
	"sort"

	"github.com/google/uuid"
)

// protection.go implements the issue-#179 relation: a restrictive file rule is
// bound to the host subtree it protects, not to the name of the definition that
// declared it.
//
// The relation is DERIVED, not stored as a second row. The tenant's definitions
// are the durable source of truth; every run computes the protection index from
// them. That choice is deliberate:
//
//   - create/update/delete/recreate and sibling creation cannot drift from the
//     declared protections, because there is no copy to update;
//   - a later tightening of the declaring definition applies to existing
//     siblings on their next run, and removing a protection requires the same
//     approval the definition lifecycle already requires;
//   - there are no half-built relation tuples: a rule either exists in a
//     validated definition or it does not.
//
// The index is tenant-scoped. A host root is deployment configuration; two
// tenants that map the same deployment root are not "siblings" and do not
// inherit each other's protections (design §8.1/§13).
//
// The relation gates the rule-evaluated surface only: the gbash file view and
// the translated argv/cwd of a mapped host command. A mapped binary's own
// syscalls remain outside the file-rule boundary (design §3.1); this change
// adds no OS-level containment claim.

// hostProtection is one deny or guardian file rule declared by a sandbox,
// expressed against the canonical host subtree it protects.
type hostProtection struct {
	// HostPath is the canonical host path prefix the rule protects. It is
	// derived from the declaring definition's canonical mount root and the
	// rule's sandbox path.
	HostPath string
	// RulePath is the rule's sandbox path in the declaring definition. It is
	// the audit/refusal copy; host paths are never published to a tenant.
	RulePath string
	// Mode is ModeDeny or ModeGuardian.
	Mode RuleMode
	// SourceID and SourceName identify the declaration. SourceName is the
	// declaring sandbox; the guardian owner is SourceOwner.
	SourceID    uuid.UUID
	SourceName  string
	SourceOwner Owner
}

// sourceLabel is the stable tenant-visible identity of the declaration.
func (p hostProtection) sourceLabel() string {
	if p.SourceName != "" {
		return p.SourceName
	}
	if p.SourceID != uuid.Nil {
		return p.SourceID.String()
	}
	return "a sibling sandbox"
}

// hostProtections is the tenant's declared protection index for one run. It is
// immutable after construction.
type hostProtections []hostProtection

// match returns the most specific deny (if any) and one guardian entry per
// declaring sandbox whose subtree covers hostPath. Deny wins over guardian; the
// caller asks every distinct guardian declaration, so one owner cannot override
// another owner's guardian by allowing the request. Entries are sorted by
// descending host-path specificity before matching, so the first (most
// specific) rule is the one named in the refusal/request.
func (p hostProtections) match(hostPath string) (*hostProtection, []hostProtection) {
	if hostPath == "" {
		return nil, nil
	}
	var deny *hostProtection
	var guardians []hostProtection
	seenGuardians := make(map[uuid.UUID]bool, len(p))
	for index := range p {
		protection := &p[index]
		if !pathWithin(hostPath, protection.HostPath) {
			continue
		}
		switch protection.Mode {
		case ModeDeny:
			if deny == nil {
				deny = protection
			}
		case ModeGuardian:
			// One declaration per source is enough: nested guardian rules from
			// the same sandbox are the same owner answering the same request.
			if protection.SourceID != uuid.Nil && seenGuardians[protection.SourceID] {
				continue
			}
			if protection.SourceID != uuid.Nil {
				seenGuardians[protection.SourceID] = true
			}
			guardians = append(guardians, *protection)
		}
	}
	return deny, guardians
}

// protectionsFromDefinitions derives the tenant protection index from the live
// definitions. currentID is excluded: the running definition's own rules are
// evaluated by the rule language, and including them here would ask the same
// owner twice. A malformed stored definition (a protected rule outside its
// declared device) fails the derivation closed instead of silently dropping
// the protection.
func protectionsFromDefinitions(defs []Definition, currentID uuid.UUID) (hostProtections, error) {
	out := make(hostProtections, 0)
	for _, def := range defs {
		if currentID != uuid.Nil && def.ID == currentID {
			continue
		}
		for _, rule := range def.Files.Rules {
			if rule.Mode != ModeDeny && rule.Mode != ModeGuardian {
				continue
			}
			rulePath := path.Clean(rule.Path)
			mount, ok := def.declaredMountFor(rulePath)
			if !ok || mount.HostPath == "" {
				return nil, errorf(CodeProtectionUnavailable,
					"sandbox %q declares a protected path %q outside a declared device; the tenant protection set cannot be evaluated",
					def.Name, rulePath)
			}
			out = append(out, hostProtection{
				HostPath:    filepath.Clean(hostSubtree(mount, rulePath)),
				RulePath:    rulePath,
				Mode:        rule.Mode,
				SourceID:    def.ID,
				SourceName:  def.Name,
				SourceOwner: def.Owner,
			})
		}
	}
	// Most specific (longest) host prefix first; the remaining keys make the
	// order deterministic for audits and tests.
	sort.SliceStable(out, func(i, j int) bool {
		left, right := out[i], out[j]
		if len(left.HostPath) != len(right.HostPath) {
			return len(left.HostPath) > len(right.HostPath)
		}
		if left.HostPath != right.HostPath {
			return left.HostPath < right.HostPath
		}
		if left.SourceName != right.SourceName {
			return left.SourceName < right.SourceName
		}
		if left.RulePath != right.RulePath {
			return left.RulePath < right.RulePath
		}
		return left.Mode < right.Mode
	})
	return out, nil
}

// tenantHostProtections loads the tenant's definitions and derives the index
// for the current run. A load failure fails closed: a run whose protection set
// cannot be evaluated must not proceed.
func (s *Service) tenantHostProtections(ctx context.Context, current Definition) (hostProtections, error) {
	defs, err := s.defs.List(ctx, current.Owner.TenantID)
	if err != nil {
		return nil, errorf(CodeProtectionUnavailable,
			"the tenant's sandbox definitions could not be loaded to evaluate host protection")
	}
	return protectionsFromDefinitions(defs, current.ID)
}
