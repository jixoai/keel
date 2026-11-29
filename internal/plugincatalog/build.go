package plugincatalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/hookset"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// Build generates the official list from `<packagesRoot>/*/plugin.yaml` and
// carries the curated community list through unchanged. It validates every
// package with the same LoadDir and engines gate the install path runs, plus
// the official gates (extensibility documents and a display name).
//
// The result is sorted; Marshal it for the checked-in document.
func Build(packagesRoot, keelVersion, sourceRef string, community []CommunityEntry) (Catalog, error) {
	keelVersion = strings.TrimSpace(keelVersion)
	if keelVersion == "" {
		return Catalog{}, errors.New("a running keel version is required for the catalog version gate")
	}
	sourceRef = strings.TrimSpace(sourceRef)
	if problem := sourceRefProblem(sourceRef); problem != "" {
		return Catalog{}, errors.New(problem)
	}
	entries, err := os.ReadDir(packagesRoot)
	if err != nil {
		return Catalog{}, fmt.Errorf("read packages root: %w", err)
	}
	official := make([]OfficialEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(packagesRoot, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, pluginpkg.PluginFileName)); err != nil {
			continue
		}
		pkg := pluginpkg.LoadDir(dir, pluginpkg.Environment{
			KeelVersion:          keelVersion,
			KnownHookEvent:       hookset.Valid,
			RequireExtensibility: true,
			RequireName:          true,
		})
		if !pkg.Usable() {
			problem := pkg.Problem
			if problem == nil {
				return Catalog{}, fmt.Errorf("%s: package is not usable", dir)
			}
			if len(problem.Fields) > 0 {
				fields, _ := json.Marshal(problem.Fields)
				return Catalog{}, fmt.Errorf("%s: %s: %s", dir, problem.Reason, fields)
			}
			return Catalog{}, fmt.Errorf("%s: %s", dir, problem.Reason)
		}
		manifest := pkg.Manifest
		if filepath.Base(pkg.Dir) != manifest.ID {
			return Catalog{}, fmt.Errorf("%s: official package directory must be named %q", dir, manifest.ID)
		}
		if err := manifest.CheckEngines(keelVersion); err != nil {
			return Catalog{}, fmt.Errorf("%s: %w", dir, err)
		}
		projected := entryForPackage(pkg, "plugins", sourceRef)
		official = append(official, projected)
	}
	catalog := Catalog{Schema: Schema, Official: official, Community: append([]CommunityEntry(nil), community...)}
	Sort(&catalog)
	if problems := Validate(catalog, keelVersion); len(problems) > 0 {
		return Catalog{}, fmt.Errorf("catalog is invalid: %s", joinProblems(problems))
	}
	return catalog, nil
}

func entryForPackage(pkg pluginpkg.Package, packagesDir, ref string) OfficialEntry {
	manifest := pkg.Manifest
	path := packagesDir + "/" + filepath.Base(pkg.Dir)
	return OfficialEntry{
		ID:           manifest.ID,
		Name:         manifest.Name,
		Version:      manifest.Version,
		Description:  manifest.Description,
		Kind:         string(manifest.Kind),
		Layer:        string(manifest.ResolvedLayer()),
		Status:       manifest.ResolvedAvailability(),
		StatusNote:   strings.TrimSpace(manifest.AvailabilityNote),
		Engines:      manifest.Engines,
		Requires:     append([]string(nil), manifest.Requires...),
		Capabilities: capabilitiesOf(manifest),
		Permissions:  manifest.Permissions,
		Source: OfficialSource{
			Kind: "official-repository",
			Ref:  ref,
			Path: path,
			URL:  "https://github.com/jixoai/keel/tree/" + ref + "/" + path,
		},
		Integrity: Integrity{Algorithm: "sha256", Digest: pkg.Hash, Scope: "package-tree"},
		Support:   SupportOfficial,
	}
}

// sourceRefProblem validates the explicit tree ref recorded in the catalog. It
// must identify the commit/tag whose package trees were hashed; it is never
// derived from the host version or a branch. A full lowercase commit or a git
// ref-safe tag is accepted.
func sourceRefProblem(ref string) string {
	if ref == "" {
		return "source ref is required: pass the commit or tag whose package trees were hashed"
	}
	if containsBadControls(ref) || strings.ContainsAny(ref, " \t\r\n") {
		return "source ref must not contain whitespace or control characters"
	}
	if isFullCommit(ref) {
		return ""
	}
	if ref == "main" || ref == "master" || ref == "HEAD" || ref == "head" {
		return "source ref must be a tag or commit, not a branch"
	}
	if ref == "." || ref == ".." || strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, "/") ||
		strings.HasSuffix(ref, "/") || strings.Contains(ref, "..") || strings.Contains(ref, "//") {
		return fmt.Sprintf("source ref %q is not a commit or tag", ref)
	}
	for _, r := range ref {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-', r == '/':
		default:
			return fmt.Sprintf("source ref %q is not a commit or tag", ref)
		}
	}
	if len(ref) > 100 {
		return "source ref must be at most 100 characters"
	}
	return ""
}

// capabilitiesOf projects a manifest's declared surface onto the names a model
// or a client sees. `provides.tools` becomes the published wire names; commands
// become `<plugin>:<name>`; CLI paths are space-joined exactly as `keel` runs
// them.
func capabilitiesOf(manifest *pluginpkg.Manifest) Capabilities {
	capabilities := Capabilities{
		Tools:     []string{},
		Hooks:     append([]string(nil), manifest.Provides.Hooks...),
		Triggers:  append([]string(nil), manifest.Provides.Triggers...),
		Commands:  []string{},
		CLI:       []string{},
		Providers: append([]string(nil), manifest.Provides.FeaturePorts...),
		Slots:     []string{},
	}
	for _, tool := range manifest.PublishedTools() {
		capabilities.Tools = append(capabilities.Tools, tool.Published)
	}
	for _, command := range manifest.PublishedCommands() {
		capabilities.Commands = append(capabilities.Commands, command.Published)
	}
	for _, capability := range manifest.Provides.CLI {
		capabilities.CLI = append(capabilities.CLI, capability.Key())
	}
	for _, slot := range manifest.Provides.Slots {
		capabilities.Slots = append(capabilities.Slots, slot.ID)
	}
	if declaration := manifest.Provides.Provider; declaration != nil {
		capabilities.Providers = append(capabilities.Providers, declaration.FeaturePorts...)
	}
	for _, providerType := range manifest.Provides.ProviderTypes {
		capabilities.Providers = append(capabilities.Providers, providerType.FeaturePorts...)
	}
	normalizeCapabilities(&capabilities)
	return capabilities
}

// Parse decodes and validates one catalog document. Unknown fields are refused:
// a catalog written by a newer schema must not be silently truncated by an
// older binary.
func Parse(raw []byte) (Catalog, error) {
	var catalog Catalog
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&catalog); err != nil {
		return Catalog{}, fmt.Errorf("decode catalog: %w", err)
	}
	var extra any
	switch err := decoder.Decode(&extra); {
	case err == nil:
		return Catalog{}, errors.New("catalog carries more than one JSON document")
	case !errors.Is(err, io.EOF):
		return Catalog{}, fmt.Errorf("decode catalog: %w", err)
	}
	Sort(&catalog)
	return catalog, nil
}

// ReadFile reads and validates a catalog file.
func ReadFile(path, keelVersion string) (Catalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Catalog{}, err
	}
	catalog, err := Parse(raw)
	if err != nil {
		return Catalog{}, err
	}
	if problems := Validate(catalog, keelVersion); len(problems) > 0 {
		return Catalog{}, fmt.Errorf("%s: %s", path, joinProblems(problems))
	}
	return catalog, nil
}

// WriteFile writes the catalog atomically. The parent directory must exist; the
// temporary file lives beside the target so a rename cannot cross devices.
func WriteFile(path string, catalog Catalog) error {
	raw, err := Marshal(catalog)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".catalog-*.json")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// Check regenerates the official list from packagesRoot and compares it with the
// catalog at path. Community entries are validated but not regenerated: they
// are curated. The returned problems are empty when the file is up to date.
func Check(packagesRoot, path, keelVersion string) ([]Problem, error) {
	existing, err := ReadFile(path, keelVersion)
	if err != nil {
		return nil, err
	}
	if len(existing.Official) == 0 {
		return nil, fmt.Errorf("%s: catalog has no official entries", path)
	}
	sourceRef := strings.TrimSpace(existing.Official[0].Source.Ref)
	if sourceRef == "" {
		return nil, fmt.Errorf("%s: catalog has no source ref to rebuild against", path)
	}
	generated, err := Build(packagesRoot, keelVersion, sourceRef, existing.Community)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	if existing.Schema != generated.Schema {
		problems = append(problems, Problem{Field: "schema", Message: fmt.Sprintf("%q, want %q", existing.Schema, generated.Schema)})
	}
	existingByID := map[string]OfficialEntry{}
	for _, entry := range existing.Official {
		existingByID[entry.ID] = entry
	}
	generatedByID := map[string]OfficialEntry{}
	for _, entry := range generated.Official {
		generatedByID[entry.ID] = entry
	}
	var ids []string
	for id := range existingByID {
		ids = append(ids, id)
	}
	for id := range generatedByID {
		if _, ok := existingByID[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		old, hadOld := existingByID[id]
		next, hasNext := generatedByID[id]
		switch {
		case !hasNext:
			problems = append(problems, Problem{Field: "official", Message: fmt.Sprintf("%s is listed but no package ships it", id)})
		case !hadOld:
			problems = append(problems, Problem{Field: "official", Message: fmt.Sprintf("%s ships but is missing from the catalog", id)})
		case !sameEntry(old, next):
			problems = append(problems, Problem{Field: "official." + id, Message: "catalog entry differs from the package manifest; run `keel plugin catalog --write`"})
		}
	}
	return problems, nil
}

func sameEntry(left, right OfficialEntry) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func joinProblems(problems []Problem) string {
	parts := make([]string, 0, len(problems))
	for _, problem := range problems {
		parts = append(parts, problem.String())
	}
	return strings.Join(parts, "; ")
}
