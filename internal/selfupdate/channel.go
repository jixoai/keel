// Update channels: stable (vX.Y.Z releases) and alpha (vX.Y.Z-alpha.N
// prereleases that only the alpha channel discovers).
//
// A channel is a client choice, not a different release page: the stable
// channel keeps reading the latest stable release (GitHub's /releases/latest
// excludes prereleases), while the alpha channel reads the repository's Atom
// release feed and selects the highest vX.Y.Z-alpha.N tag. The feed is served
// by github.com without a token and is not subject to the API's 60 requests
// per IP per hour limit; a mirror rewrites it like every other release URL.
package selfupdate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Channel selects which release lane the updater follows.
type Channel string

const (
	// ChannelStable follows stable vX.Y.Z releases and never offers a
	// prerelease.
	ChannelStable Channel = "stable"
	// ChannelAlpha follows vX.Y.Z-alpha.N prereleases.
	ChannelAlpha Channel = "alpha"
)

// NormalizeChannel resolves a channel value. Empty means stable; only
// "stable" and "alpha" are accepted, so a typo fails the check instead of
// silently staying on stable or drifting to alpha.
func NormalizeChannel(raw string) (Channel, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "stable":
		return ChannelStable, nil
	case "alpha":
		return ChannelAlpha, nil
	default:
		return "", fmt.Errorf("selfupdate: invalid update channel %q (want stable or alpha)", raw)
	}
}

// ValidateChannel reports whether raw is an accepted channel value (empty is
// the stable default).
func ValidateChannel(raw string) error {
	_, err := NormalizeChannel(raw)
	return err
}

// canonicalChannel stores the lowercase form and keeps empty as empty, so
// update.json only records an explicit choice.
func canonicalChannel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(trimmed)
}

// alphaTagPattern is the strict prerelease tag form: an optional v, X.Y.Z
// digits, -alpha. and a positive serial without leading zeros. The tag becomes
// one path segment of the download base, so a slash or another suffix is
// refused.
var alphaTagPattern = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)-alpha\.([1-9][0-9]*)$`)

// alphaTag is one parsed vX.Y.Z-alpha.N tag.
type alphaTag struct {
	Base   string
	Number int
}

// parseAlphaTag reports whether tag is the alpha release form and returns its
// base version and serial.
func parseAlphaTag(tag string) (alphaTag, bool) {
	if tag == "" || strings.TrimSpace(tag) != tag {
		return alphaTag{}, false
	}
	match := alphaTagPattern.FindStringSubmatch(tag)
	if match == nil {
		return alphaTag{}, false
	}
	number, err := strconv.Atoi(match[2])
	if err != nil || number <= 0 {
		return alphaTag{}, false
	}
	return alphaTag{Base: match[1], Number: number}, true
}

// validAlphaTag reports whether tag is v?X.Y.Z-alpha.N.
func validAlphaTag(tag string) bool {
	_, ok := parseAlphaTag(tag)
	return ok
}

// isPrereleaseTag reports whether tag carries a prerelease suffix.
func isPrereleaseTag(tag string) bool {
	return strings.Contains(strings.TrimPrefix(strings.TrimSpace(tag), "v"), "-")
}

// compareAlphaVersions compares two versions on the alpha channel. It returns
// -1 when a is older than b, 0 when equal, 1 when a is newer.
//
// The numeric base follows semantic versioning. On the same base, an alpha
// prerelease is treated as newer than the stable build: the workflow tags
// v<base>-alpha.N from main's version constant, which is still the last
// released base, so a stable 0.40.0 user who opts into the alpha channel must
// be offered v0.40.0-alpha.1. Two alpha tags compare by their serial; alpha.10
// is newer than alpha.9.
func compareAlphaVersions(a, b string) (int, error) {
	baseA, err := baseVersion(a)
	if err != nil {
		return 0, err
	}
	baseB, err := baseVersion(b)
	if err != nil {
		return 0, err
	}
	numsA, err := versionNumbers(baseA)
	if err != nil {
		return 0, err
	}
	numsB, err := versionNumbers(baseB)
	if err != nil {
		return 0, err
	}
	if cmp := compareNumberLists(numsA, numsB); cmp != 0 {
		return cmp, nil
	}
	tagA, alphaA := parseAlphaTag(a)
	tagB, alphaB := parseAlphaTag(b)
	switch {
	case alphaA && alphaB:
		switch {
		case tagA.Number < tagB.Number:
			return -1, nil
		case tagA.Number > tagB.Number:
			return 1, nil
		default:
			return 0, nil
		}
	case alphaA && !alphaB:
		// On the alpha channel a prerelease of the same base supersedes the
		// stable build that shares its base.
		return 1, nil
	case !alphaA && alphaB:
		return -1, nil
	default:
		return 0, nil
	}
}

// EffectiveChannelLabel is the channel label reported for a check result.
func EffectiveChannelLabel(u *Updater, result Result) string {
	if result.Channel != "" {
		return result.Channel
	}
	if u != nil {
		return string(u.EffectiveChannel())
	}
	return string(ChannelStable)
}

// compareStableVersions compares a stable latest release to the running
// version on the stable channel. Numeric comparison as usual; on the same
// base, a stable release supersedes a running prerelease of that base (so
// switching from alpha back to stable offers the stable build of the same
// base), while equal stable versions are equal.
func compareStableVersions(latest, current string) (int, error) {
	cmp, err := compareVersions(latest, current)
	if err != nil {
		return 0, err
	}
	if cmp != 0 {
		return cmp, nil
	}
	if isPrereleaseTag(current) && !isPrereleaseTag(latest) {
		return 1, nil
	}
	return 0, nil
}

// baseVersion strips the v prefix and any -prerelease / +build suffix.
func baseVersion(v string) (string, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return "", fmt.Errorf("selfupdate: invalid version %q", v)
	}
	return v, nil
}

// compareNumberLists compares dotted numeric versions component by component,
// padding a shorter list with zeros.
func compareNumberLists(pa, pb []int) int {
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}
