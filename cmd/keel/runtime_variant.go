// Build variants of the keel product binary. The release publishes three:
//
//	keel        thin: web client embedded, PostgreSQL runtime downloaded on
//	            first `start`/`install` and verified against the release sums
//	keel-full   self-contained: web client and PostgreSQL runtime embedded
//	keel-lite   SQLite-only: web client embedded, no PostgreSQL at all
//
// A plain `go build ./cmd/keel` (a source checkout) is the source variant: no
// bundled runtime, external PostgreSQL on PATH and web/dist, exactly as before.
//
// Exactly one build tag selects the release variant; the per-tag files define
// buildVariant, so combining tags is a compile-time error rather than a
// silently surprising binary.
package main

import "runtime"

type runtimeVariant int

// currentRuntimeVariant is defined by the per-tag buildVariant files.
func currentRuntimeVariant() runtimeVariant { return buildVariant() }

const (
	variantSource runtimeVariant = iota
	variantThin
	variantFull
	variantLite
)

func (v runtimeVariant) String() string {
	switch v {
	case variantThin:
		return "thin"
	case variantFull:
		return "full"
	case variantLite:
		return "lite"
	default:
		return "source"
	}
}

// assetStem is both the release archive prefix and the binary name inside the
// archive. `keel update` uses it to update a binary to the same variant.
func (v runtimeVariant) assetStem() string {
	switch v {
	case variantFull:
		return "keel-full"
	case variantLite:
		return "keel-lite"
	default:
		return "keel"
	}
}

func (v runtimeVariant) binaryName() string {
	name := v.assetStem()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// supportsPostgres reports whether this variant can provide a PostgreSQL
// runtime (embedded or downloaded). The lite and source variants cannot.
func (v runtimeVariant) supportsPostgres() bool {
	return v == variantFull || v == variantThin
}

func (v runtimeVariant) downloadsPostgres() bool { return v == variantThin }

func (v runtimeVariant) bundlesPostgres() bool { return v == variantFull }

// hasInstallableAssets is the `keel install` gate. A desktop app needs both a
// PostgreSQL source and the packaged web client; lite cannot satisfy it.
func hasInstallableAssets() bool {
	return currentRuntimeVariant().supportsPostgres() && hasEmbeddedWeb()
}
