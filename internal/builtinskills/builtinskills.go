// Package builtinskills ships the Keel manuals inside the keel binary.
//
// The manuals live as ordinary Agent Skills bundles under skills/<name>/SKILL.md
// and are embedded with go:embed. Hosts treat them as the lowest-priority
// discovery root: a user root or tenant library skill with the same name wins,
// and a built-in name is never registered twice.
//
// The embedded tree is materialised once per process into a content-addressed
// directory under os.TempDir so artifacts that read a skill directory (linked
// files, prompt locations, `skills view {file}`) work exactly like a
// filesystem root. The directory name is derived from the embedded bytes, so a
// rebuilt binary with edited manuals lands in a fresh directory and never
// serves a stale copy. Nothing here executes a skill resource.
package builtinskills

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/jixoai/keel/internal/skills"
)

// SourceBuiltin is the source label every built-in manual carries. It appears
// in the system-prompt skill index (<source>builtin</source>), the skills tool
// list/view projection, the settings API and `keel skills`.
const SourceBuiltin = "builtin"

// embeddedSkills is the built-in bundle tree. Every skill is a directory with
// SKILL.md at its root.
//
//go:embed skills
var embeddedSkills embed.FS

// embeddedRoot is the directory name inside embeddedSkills.
const embeddedRoot = "skills"

var (
	cacheMu       sync.Mutex
	cachedRoot    string
	cachedBundles []*skills.Bundle
)

// Names returns the sorted names of the built-in manuals.
func Names() []string {
	names, err := embeddedNames()
	if err != nil {
		return nil
	}
	return names
}

func embeddedNames() ([]string, error) {
	entries, err := fs.ReadDir(embeddedSkills, embeddedRoot)
	if err != nil {
		return nil, fmt.Errorf("builtinskills: read embedded skills: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// Bundles returns the embedded manuals as parsed skill bundles. Each bundle's
// Skill.Path points at its materialised SKILL.md, Skill.Source is
// SourceBuiltin, and the bundle hash is the canonical bundle identity. The
// returned slice and bundles are read-only to callers.
func Bundles() ([]*skills.Bundle, error) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cachedBundles != nil {
		return append([]*skills.Bundle(nil), cachedBundles...), nil
	}
	root, err := materializeLocked()
	if err != nil {
		return nil, err
	}
	names, err := embeddedNames()
	if err != nil {
		return nil, err
	}
	bundles := make([]*skills.Bundle, 0, len(names))
	for _, name := range names {
		dir := filepath.Join(root, name)
		bundle, err := skills.LoadBundle(dir)
		if err != nil {
			return nil, fmt.Errorf("builtinskills: load embedded skill %q: %w", name, err)
		}
		withPath := bundle.WithPath(dir)
		if withPath.Skill != nil {
			withPath.Skill.Source = SourceBuiltin
		}
		bundles = append(bundles, withPath)
	}
	cachedRoot = root
	cachedBundles = bundles
	return append([]*skills.Bundle(nil), bundles...), nil
}

// Skills returns the built-in manual definitions ordered by name.
func Skills() ([]skills.Skill, error) {
	bundles, err := Bundles()
	if err != nil {
		return nil, err
	}
	out := make([]skills.Skill, 0, len(bundles))
	for _, bundle := range bundles {
		if bundle == nil || bundle.Skill == nil {
			continue
		}
		out = append(out, *bundle.Skill)
	}
	return out, nil
}

// Root returns the materialised directory that contains one subdirectory per
// built-in skill. Hosts and tests can use it as a discovery root.
func Root() (string, error) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	return materializeLocked()
}

// materializeLocked must be called with cacheMu held.
func materializeLocked() (string, error) {
	files, err := embeddedFiles()
	if err != nil {
		return "", err
	}
	identity := treeIdentity(files)
	base := filepath.Join(os.TempDir(), "keel-builtin-skills")
	root := filepath.Join(base, identity)
	if treeComplete(root, files) {
		return root, nil
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", fmt.Errorf("builtinskills: create cache root: %w", err)
	}
	temp, err := os.MkdirTemp(base, ".materialize-*")
	if err != nil {
		return "", fmt.Errorf("builtinskills: temp dir: %w", err)
	}
	defer os.RemoveAll(temp)
	// Stage the tree under a single subdirectory, then publish that directory
	// with one rename: the final content-addressed path appears complete, never
	// as a half-written tree another process could adopt.
	stage := filepath.Join(temp, "tree")
	if err := os.Mkdir(stage, 0o755); err != nil {
		return "", fmt.Errorf("builtinskills: stage dir: %w", err)
	}
	paths := make([]string, 0, len(files))
	for rel := range files {
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		target := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", fmt.Errorf("builtinskills: create %s: %w", rel, err)
		}
		mode := os.FileMode(0o644)
		if strings.HasPrefix(rel, "scripts/") || strings.Contains(rel, "/scripts/") {
			mode = 0o755
		}
		if err := os.WriteFile(target, files[rel], mode); err != nil {
			return "", fmt.Errorf("builtinskills: write %s: %w", rel, err)
		}
	}
	// Publish atomically. A concurrent process may have published the same
	// content-addressed tree first; that is success, not a conflict. A corrupt
	// or partial tree left at the final path by an earlier crash, crash between
	// the two renames, or manual edit is quarantined and replaced so the next
	// call repairs instead of serving stale bytes.
	if err := os.Rename(stage, root); err != nil {
		if treeComplete(root, files) {
			return root, nil
		}
		quarantine, qErr := os.MkdirTemp(base, ".stale-*")
		if qErr != nil {
			return "", fmt.Errorf("builtinskills: quarantine stale tree: %w", qErr)
		}
		defer os.RemoveAll(quarantine)
		if moveErr := os.Rename(root, filepath.Join(quarantine, "tree")); moveErr != nil {
			if treeComplete(root, files) {
				return root, nil
			}
			return "", fmt.Errorf("builtinskills: replace stale tree %s: %w", root, err)
		}
		if publishErr := os.Rename(stage, root); publishErr != nil {
			if treeComplete(root, files) {
				return root, nil
			}
			return "", fmt.Errorf("builtinskills: publish %s: %w", root, publishErr)
		}
		return root, nil
	}
	return root, nil
}

// embeddedFiles reads every regular file under the embedded skills tree, keyed
// by its slash-separated path relative to the embedded root (skill-name/file).
func embeddedFiles() (map[string][]byte, error) {
	files := make(map[string][]byte)
	err := fs.WalkDir(embeddedSkills, embeddedRoot, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel := strings.TrimPrefix(current, embeddedRoot+"/")
		if rel == current || rel == "" {
			return fmt.Errorf("builtinskills: unexpected embedded path %q", current)
		}
		clean := path.Clean(rel)
		if clean != rel || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("builtinskills: unsafe embedded path %q", rel)
		}
		raw, err := embeddedSkills.ReadFile(current)
		if err != nil {
			return err
		}
		files[rel] = raw
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("builtinskills: walk embedded skills: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("builtinskills: embedded skills tree is empty")
	}
	return files, nil
}

func treeIdentity(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for rel := range files {
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	hash := sha256.New()
	for _, rel := range paths {
		hash.Write([]byte(rel))
		hash.Write([]byte{0})
		hash.Write(files[rel])
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))[:32]
}

func treeComplete(root string, files map[string][]byte) bool {
	if root == "" {
		return false
	}
	for rel, content := range files {
		target := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(target)
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(content)) {
			return false
		}
		// Compare bytes, not just size: a same-length partial or edited file
		// must be re-materialised rather than served as this build's manual.
		current, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(current, content) {
			return false
		}
	}
	return true
}
