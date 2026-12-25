package skills

// Support-file reading (change keel-skills-official-plugin): a skill's
// progressive disclosure extends beyond SKILL.md. The Agent Skills host
// contract lets a model request one resource under the skill directory's
// support roots (`references/`, `templates/`, `scripts/`, `assets/`), and
// HarnessAgent's `skill_view(name, file_path)` is the reference behaviour.
//
// The resolver is deliberately narrower than a file read: the caller supplies
// only a relative path, only the four support roots are addressable, and every
// path is checked twice — lexically (no `..`, no absolute segment) and after
// `EvalSymlinks` (the resolved file must still live inside the resolved skill
// directory). Symlinks are refused outright, exactly like LoadBundle refuses
// them: a version's bytes must come from the version. Directories, devices and
// other non-regular entries are not files to serve.
//
// Nothing here executes a resource. A `scripts/deploy.sh` is bytes to hand to
// the model; running it stays the bash tool's job (sandbox, jobs, output
// bounds). internal/skills still imports no os/exec.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// MaxSupportFileBytes bounds one linked file handed to the model. It is
	// text context, not an arbitrary download: 1 MiB is the published limit.
	MaxSupportFileBytes = 1 << 20
)

// SupportRoots are the only directories a linked-file request may address.
// They are the Agent Skills resource roots; SKILL.md itself is not requestable
// through this resolver (view already returns its body).
var SupportRoots = []string{"references", "templates", "scripts", "assets"}

// Support-file errors are typed so the tool surface can answer the model with
// a stable code (invalid_arguments / not_found / file_too_large / file_not_text)
// instead of guessing from a message.
var (
	// ErrSupportPathInvalid reports a path outside the request grammar: empty,
	// absolute, containing `..`, a NUL byte, a backslash or a hidden segment.
	ErrSupportPathInvalid = errors.New("skills: invalid support file path")
	// ErrSupportFileNotFound reports a path that does not address a regular
	// file under a support root (including a symlink, which is never served).
	ErrSupportFileNotFound = errors.New("skills: support file not found")
	// ErrSupportFileTooLarge reports a file above MaxSupportFileBytes.
	ErrSupportFileTooLarge = errors.New("skills: support file exceeds the size limit")
	// ErrSupportFileNotText reports bytes that are not readable text (invalid
	// UTF-8 or containing NUL).
	ErrSupportFileNotText = errors.New("skills: support file is not text")
)

// SupportFile is one resolved linked file.
type SupportFile struct {
	// Path is the requested path, canonicalised: slash-separated, relative to
	// the skill directory (`references/api.md`).
	Path string
	// AbsolutePath is the resolved host path the bytes were read from.
	AbsolutePath string
	// Bytes is the file's byte length.
	Bytes int64
	// Content is the UTF-8 text.
	Content string
}

// ResolveSupportFile validates rel against the skill directory and reads it.
//
// Validation order matters: the path grammar and the root allowlist are
// checked before the filesystem is touched, so a traversal attempt reads
// nothing; the containment re-check after EvalSymlinks is what refuses a
// symlinked intermediate directory that would otherwise escape the skill.
func ResolveSupportFile(skillDir, rel string) (SupportFile, error) {
	clean, err := validateSupportPath(rel)
	if err != nil {
		return SupportFile{}, err
	}
	if strings.TrimSpace(skillDir) == "" {
		return SupportFile{}, fmt.Errorf("%w: the skill has no directory", ErrSupportFileNotFound)
	}

	base, err := filepath.Abs(skillDir)
	if err != nil {
		return SupportFile{}, fmt.Errorf("%w: resolve %q: %v", ErrSupportFileNotFound, skillDir, err)
	}
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return SupportFile{}, fmt.Errorf("%w: the skill directory is not readable", ErrSupportFileNotFound)
	}

	target := filepath.Join(realBase, filepath.FromSlash(clean))
	info, err := os.Lstat(target)
	if err != nil {
		return SupportFile{}, fmt.Errorf("%w: %s", ErrSupportFileNotFound, clean)
	}
	if !info.Mode().IsRegular() {
		// A symlink, directory, socket or device is not a linked file. The
		// symlink case is the escape attempt: it is refused without following.
		return SupportFile{}, fmt.Errorf("%w: %s is not a regular file", ErrSupportFileNotFound, clean)
	}
	if info.Size() > MaxSupportFileBytes {
		return SupportFile{}, fmt.Errorf("%w: %s is %d bytes (limit %d)", ErrSupportFileTooLarge, clean, info.Size(), MaxSupportFileBytes)
	}

	// Re-check containment after resolving the final file. The lexical check
	// already refuses `..`; this catches a symlinked support directory that
	// resolves outside the skill tree.
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return SupportFile{}, fmt.Errorf("%w: %s", ErrSupportFileNotFound, clean)
	}
	if !containedIn(realBase, realTarget) {
		return SupportFile{}, fmt.Errorf("%w: %s resolves outside the skill directory", ErrSupportFileNotFound, clean)
	}

	raw, err := os.ReadFile(realTarget)
	if err != nil {
		return SupportFile{}, fmt.Errorf("%w: %s", ErrSupportFileNotFound, clean)
	}
	if int64(len(raw)) > MaxSupportFileBytes {
		return SupportFile{}, fmt.Errorf("%w: %s is %d bytes (limit %d)", ErrSupportFileTooLarge, clean, len(raw), MaxSupportFileBytes)
	}
	if !isText(raw) {
		return SupportFile{}, fmt.Errorf("%w: %s", ErrSupportFileNotText, clean)
	}
	return SupportFile{Path: clean, AbsolutePath: realTarget, Bytes: int64(len(raw)), Content: string(raw)}, nil
}

// ListSupportFiles returns the linked files present under the skill directory,
// keyed by support root. Only populated roots appear, so a plain `view` can
// publish `linkedFiles` without listing four empty keys. A missing directory
// or unsupported root is not an error: discovery is advisory, and the caller
// may be looking at a virtual skill path.
//
// Symlinks, hidden entries and node_modules are skipped for the same reasons
// LoadBundle skips them: they are not part of the skill's content identity.
func ListSupportFiles(skillDir string) map[string][]string {
	out := make(map[string][]string, len(SupportRoots))
	if strings.TrimSpace(skillDir) == "" {
		return out
	}
	base, err := filepath.Abs(skillDir)
	if err != nil {
		return out
	}
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return out
	}
	total := 0
	for _, root := range SupportRoots {
		rootDir := filepath.Join(realBase, root)
		info, err := os.Lstat(rootDir)
		if err != nil || !info.IsDir() {
			continue
		}
		entries := make([]string, 0, 8)
		_ = filepath.WalkDir(rootDir, func(current string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || current == rootDir {
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			if total >= MaxBundleFiles {
				return filepath.SkipAll
			}
			rel, relErr := filepath.Rel(rootDir, current)
			if relErr != nil {
				return nil
			}
			entries = append(entries, filepath.ToSlash(rel))
			total++
			return nil
		})
		if len(entries) > 0 {
			sort.Strings(entries)
			out[root] = entries
		}
	}
	return out
}

// validateSupportPath enforces the request grammar and the root allowlist.
// It returns the canonical slash path.
func validateSupportPath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	rel = strings.TrimPrefix(rel, "./")
	switch {
	case rel == "":
		return "", fmt.Errorf("%w: the path is empty", ErrSupportPathInvalid)
	case strings.ContainsRune(rel, '\x00'):
		return "", fmt.Errorf("%w: the path contains a NUL byte", ErrSupportPathInvalid)
	case strings.Contains(rel, `\`):
		return "", fmt.Errorf("%w: path %q must use forward slashes", ErrSupportPathInvalid, rel)
	case path.IsAbs(rel) || strings.HasPrefix(rel, "/"):
		return "", fmt.Errorf("%w: path %q must be relative", ErrSupportPathInvalid, rel)
	}
	clean := path.Clean(rel)
	if clean != rel {
		return "", fmt.Errorf("%w: path %q is not canonical", ErrSupportPathInvalid, rel)
	}
	segments := strings.Split(rel, "/")
	if len(segments) < 2 {
		return "", fmt.Errorf("%w: path %q must name a file under one of: %s", ErrSupportPathInvalid, rel, strings.Join(SupportRoots, ", "))
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("%w: path %q contains %q", ErrSupportPathInvalid, rel, segment)
		}
		if strings.HasPrefix(segment, ".") || segment == "node_modules" {
			return "", fmt.Errorf("%w: path %q is not skill content (hidden or node_modules)", ErrSupportPathInvalid, rel)
		}
	}
	if !isSupportRoot(segments[0]) {
		return "", fmt.Errorf("%w: root %q is not one of: %s", ErrSupportPathInvalid, segments[0], strings.Join(SupportRoots, ", "))
	}
	return rel, nil
}

func isSupportRoot(segment string) bool {
	for _, root := range SupportRoots {
		if segment == root {
			return true
		}
	}
	return false
}

// containedIn reports whether target lives inside base. Both are already
// resolved host paths.
func containedIn(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	if rel == "." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

// isText reports whether raw is content a model can read: valid UTF-8 with no
// NUL byte. A PNG header or a compiled object fails both checks.
func isText(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	return !bytes.ContainsRune(raw, '\x00')
}
