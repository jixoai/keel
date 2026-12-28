package access

// Host path redaction for tenant-visible policy surfaces (change
// keel-bash-host-exec, #621; S3). The canonical host executable path is
// operator-only detail: tenant-facing refusal reasons, approval prompts, audit
// projections, OwnerBot errors and CLI output name the executable basename and
// the rule/scope identity, never the deployment's absolute filesystem layout
// (design §3.5 / §6.7; spec "audit carries no host path").

import (
	"regexp"
	"strings"

	"github.com/jixoai/keel/internal/execpolicy"
)

var (
	// quotedHostPathPattern matches an absolute path inside double quotes (the
	// %q formatting of a target label or declared mapping) on POSIX and
	// Windows.
	quotedHostPathPattern = regexp.MustCompile(`"(?:/[^"]*|[A-Za-z]:\\[^"]*|\\\\[^"]*)"`)
	// bareHostPathPattern matches an unquoted absolute path token with its
	// leading boundary preserved by the replacement.
	bareHostPathPattern = regexp.MustCompile(`(?:^|[\s(=])(/[^\s"',;)]+|[A-Za-z]:\\[^\s"',;)]+|\\\\[^\s"',;)]+)`)
)

// HostExecutableDisplayName returns the tenant-safe display name of a host
// executable target or path: its basename, never the absolute host path.
func HostExecutableDisplayName(raw string) string {
	base := execpolicy.Basename(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return base
}

// RedactHostPaths replaces every absolute host path token in tenant-visible
// text with its basename while preserving the surrounding wording. It is the
// shared projection for refusal reasons, prompts, audit details, OwnerBot
// errors and CLI output.
func RedactHostPaths(text string) string {
	if text == "" {
		return text
	}
	text = quotedHostPathPattern.ReplaceAllStringFunc(text, func(match string) string {
		inner := match[1 : len(match)-1]
		base := HostExecutableDisplayName(inner)
		if base == "" {
			base = "executable"
		}
		return `"` + base + `"`
	})
	return bareHostPathPattern.ReplaceAllStringFunc(text, func(match string) string {
		prefixLen := len(match) - len(strings.TrimLeft(match, " \t(= "))
		prefix := match[:prefixLen]
		path := strings.TrimSpace(match[prefixLen:])
		base := HostExecutableDisplayName(path)
		if base == "" {
			base = "executable"
		}
		return prefix + base
	})
}

// RedactReasons returns a tenant-safe copy of policy loosening/escalation
// reasons: host paths become executable basenames while rule/scope/mode wording
// is preserved. A nil slice stays nil.
func RedactReasons(reasons []string) []string {
	if reasons == nil {
		return nil
	}
	out := make([]string, len(reasons))
	for i, reason := range reasons {
		out[i] = RedactHostPaths(reason)
	}
	return out
}
