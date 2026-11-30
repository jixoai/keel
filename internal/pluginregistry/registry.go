// Package pluginregistry defines the static plugin manifest and the
// compile-time plugin registry described by keel-runtime-architecture
// (section 5: static plugins, processes and hot restart).
//
// The package is deliberately pure: a manifest is a Go value compiled into the
// kernel or into a process-plugin binary, and the registry is populated by
// registration calls in that same build. Nothing here discovers plugins on
// disk, reads a package index, or loads code at runtime. Installing or
// replacing a static plugin therefore requires a kernel rebuild/restart,
// exactly as the hot-restart spec requires. Distribution (versions, signatures,
// artifact downloads) is a separate concern that may copy files; it must never
// call a loader.
//
// Process-plugin executables are absolute paths; PATH lookup is not part of the
// contract. A capability may be provided by alternative implementations (for
// example sqlite/postgres for "storage") only when Manifest.Implementation
// differs; two providers with the same capability and implementation collide.
//
// A plugin declares one of two runtimes:
//
//   - inproc:  the code is linked into the kernel and restarts with it.
//   - process: the kernel (or daemon) supervises a separate executable and
//     talks to it over the local protocol implemented by internal/pluginhost.
//
// RefuseDynamicLoad exists so packaging/install code has one explicit refusal
// for shared objects instead of quietly reaching for plugin.Open. This package
// does not import the standard library's plugin package, and it exposes no
// Load/Open API.
package pluginregistry

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Runtime is a plugin's execution mode. It is a closed set.
type Runtime string

const (
	// RuntimeInProc plugins are compiled into the kernel. They start and stop
	// with it and recover from durable state after a kernel restart.
	RuntimeInProc Runtime = "inproc"
	// RuntimeProcess plugins run in a supervised OS process and speak the
	// local plugin protocol. They survive a kernel-only restart.
	RuntimeProcess Runtime = "process"
)

const (
	// MaxIDLength bounds a plugin id so it can be used as a map key, an
	// environment value and a state-directory name.
	MaxIDLength = 128
	// MaxVersionLength bounds the opaque version string.
	MaxVersionLength = 128
	// MaxCapabilityLength bounds a declared capability name.
	MaxCapabilityLength = 128
)

// Errors callers match with errors.Is.
var (
	// ErrInvalidManifest marks every manifest/identity validation failure.
	ErrInvalidManifest = errors.New("pluginregistry: invalid manifest")
	// ErrDuplicateID is returned when an id is registered twice. A static
	// build contains one version of a plugin; a second copy would make the
	// process/handshake identity ambiguous.
	ErrDuplicateID = errors.New("pluginregistry: duplicate plugin id")
	// ErrDuplicateCapability is returned when two plugins claim the same
	// capability name; the dependency graph and handshake would be ambiguous.
	ErrDuplicateCapability = errors.New("pluginregistry: duplicate capability provider")
	// ErrRuntimeCodeLoading means the caller tried to treat a loadable object
	// as a plugin artifact. Static plugins are linked in; process plugins are
	// executables, never shared libraries loaded into the kernel.
	ErrRuntimeCodeLoading = errors.New("pluginregistry: runtime code loading is refused")
)

// loadableObject matches shared-library, bundle and linkable-object file names,
// including versioned sonames such as libfoo.so.1. None of these may be treated
// as a process-plugin executable.
var loadableObject = regexp.MustCompile(`(?i)\.(so|dylib|dll|sl|bundle|o|a|wasm)(\.[0-9]+)*$`)

// Manifest is the compile-time declaration of one plugin.
//
// For RuntimeProcess, Executable and Args are the supervised process command.
// For RuntimeInProc they must be empty: an in-process plugin has no separate
// artifact, and carrying a path would invite a loader.
type Manifest struct {
	// ID is the stable identity used by the registry, the process handshake
	// and the state directory. It is not a display name.
	ID string
	// Version is the exact plugin version. The handshake must report the same
	// version; a mismatch is refused rather than silently upgraded.
	Version string
	// Runtime selects in-process or supervised-process execution.
	Runtime Runtime
	// Capabilities are the service names the plugin exposes. The handshake
	// must report exactly this set.
	Capabilities []string
	// Executable is the process-plugin command. It MUST be absolute: PATH
	// lookup is not part of the plugin contract, and a supervisor re-verifies
	// the file identity before launch. It must not be a shared object.
	Executable string
	// Implementation distinguishes alternative providers of one capability
	// (for example sqlite and postgres for "storage"). Empty means the sole or
	// default implementation; two plugins may share a capability only when
	// their implementation names differ.
	Implementation string
	// Args are passed to Executable verbatim.
	Args []string
}

// Validate checks one manifest without consulting the filesystem.
func (m Manifest) Validate() error {
	if err := ValidateIdentity(m.ID, m.Version, m.Capabilities); err != nil {
		return err
	}
	if err := ValidateImplementation(m.Implementation); err != nil {
		return err
	}
	switch m.Runtime {
	case RuntimeInProc:
		if m.Executable != "" || len(m.Args) > 0 {
			return invalid("plugin %q is inproc and must not declare an executable or args", m.ID)
		}
	case RuntimeProcess:
		if m.Executable == "" {
			return invalid("plugin %q is a process plugin and needs an executable", m.ID)
		}
		if m.Executable != strings.TrimSpace(m.Executable) {
			return invalid("plugin %q executable has surrounding whitespace", m.ID)
		}
		if !filepath.IsAbs(m.Executable) {
			return invalid("plugin %q executable %q must be absolute; PATH lookup is not part of the contract", m.ID, m.Executable)
		}
		if strings.IndexByte(m.Executable, 0) >= 0 {
			return invalid("plugin %q executable contains a NUL byte", m.ID)
		}
		if err := RefuseDynamicLoad(m.Executable); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidManifest, err)
		}
		for i, arg := range m.Args {
			if strings.IndexByte(arg, 0) >= 0 {
				return invalid("plugin %q arg %d contains a NUL byte", m.ID, i)
			}
		}
	default:
		return invalid("plugin %q runtime %q is not %q or %q", m.ID, m.Runtime, RuntimeInProc, RuntimeProcess)
	}
	return nil
}

// ValidateIdentity checks the id, version and capability set shared by a
// manifest and a process handshake. The server side uses it without inventing
// an executable path.
func ValidateIdentity(id, version string, capabilities []string) error {
	if err := validateID(id); err != nil {
		return err
	}
	if err := validateVersion(version); err != nil {
		return err
	}
	return validateCapabilities(capabilities)
}

// ValidateImplementation checks the optional alternative-implementation token.
func ValidateImplementation(implementation string) error {
	if implementation == "" {
		return nil
	}
	return validateCapabilityName(implementation, "implementation")
}

// RefuseDynamicLoad returns ErrRuntimeCodeLoading when path names a shared
// object. A process-plugin executable is allowed; a .so/.dylib/.dll is not.
func RefuseDynamicLoad(path string) error {
	if loadableObject.MatchString(filepath.Base(strings.TrimSpace(path))) {
		return fmt.Errorf("%w: %q is a loadable object; static plugins are linked into the kernel and process plugins ship an executable", ErrRuntimeCodeLoading, path)
	}
	return nil
}

// Registry is the compile-time plugin set. Registration is the only mutation;
// there is no Unregister, Replace or Reload, because changing the set requires
// a new kernel build.
type Registry struct {
	mu           sync.RWMutex
	byID         map[string]Manifest
	folded       map[string]string
	capabilities map[string]string
}

// New validates and registers every manifest in declaration order.
func New(manifests ...Manifest) (*Registry, error) {
	registry := &Registry{
		byID:         make(map[string]Manifest, len(manifests)),
		folded:       make(map[string]string, len(manifests)),
		capabilities: make(map[string]string),
	}
	for _, manifest := range manifests {
		if err := registry.Register(manifest); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

// Register adds one static plugin. The stored copy owns its slices.
func (r *Registry) Register(manifest Manifest) error {
	if r == nil {
		return errors.New("pluginregistry: Register on a nil Registry")
	}
	if err := manifest.Validate(); err != nil {
		return err
	}
	stored := manifest.clone()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = make(map[string]Manifest)
		r.folded = make(map[string]string)
		r.capabilities = make(map[string]string)
	}
	if existing, ok := r.byID[stored.ID]; ok {
		return fmt.Errorf("%w: %q (registered version %s, new version %s)", ErrDuplicateID, stored.ID, existing.Version, stored.Version)
	}
	folded := strings.ToLower(stored.ID)
	if existing, ok := r.folded[folded]; ok {
		return fmt.Errorf("%w: %q collides case-insensitively with %q", ErrDuplicateID, stored.ID, existing)
	}
	for _, capability := range stored.Capabilities {
		key := capabilityKey(capability, stored.Implementation)
		if owner, ok := r.capabilities[key]; ok && owner != stored.ID {
			if stored.Implementation == "" {
				return fmt.Errorf("%w: %q is claimed by both %q and %q", ErrDuplicateCapability, capability, owner, stored.ID)
			}
			return fmt.Errorf("%w: %q (implementation %q) is claimed by both %q and %q", ErrDuplicateCapability, capability, stored.Implementation, owner, stored.ID)
		}
	}
	for _, capability := range stored.Capabilities {
		r.capabilities[capabilityKey(capability, stored.Implementation)] = stored.ID
	}
	r.folded[folded] = stored.ID
	r.byID[stored.ID] = stored
	return nil
}

// Lookup returns a copy of one manifest.
func (r *Registry) Lookup(id string) (Manifest, bool) {
	if r == nil {
		return Manifest{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	manifest, ok := r.byID[id]
	if !ok {
		return Manifest{}, false
	}
	return manifest.clone(), true
}

// List returns every manifest sorted by id, so listing is deterministic
// regardless of registration/init order.
func (r *Registry) List() []Manifest {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	if len(r.byID) == 0 {
		r.mu.RUnlock()
		return nil
	}
	out := make([]Manifest, 0, len(r.byID))
	for _, manifest := range r.byID {
		out = append(out, manifest.clone())
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Len reports the number of registered plugins.
func (r *Registry) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.byID)
}

func (m Manifest) clone() Manifest {
	m.Capabilities = append([]string(nil), m.Capabilities...)
	m.Args = append([]string(nil), m.Args...)
	return m
}

// ValidateID checks the plugin-id grammar without a manifest. Process-plugin
// state directories are named from this id, so the grammar is Windows-safe and
// path-safe.
func ValidateID(id string) error { return validateID(id) }

// ValidateVersion checks the strict semver shape used by manifests and the
// process handshake.
func ValidateVersion(version string) error { return validateVersion(version) }

func validateID(id string) error {
	if id == "" {
		return invalid("plugin id is required")
	}
	if id != strings.TrimSpace(id) {
		return invalid("plugin id %q has surrounding whitespace", id)
	}
	if len(id) > MaxIDLength {
		return invalid("plugin id %q is longer than %d bytes", id, MaxIDLength)
	}
	if strings.HasSuffix(id, ".") {
		return invalid("plugin id %q must not end with a dot", id)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if i == 0 && !asciiAlphaNumeric(c) {
			return invalid("plugin id %q must start with a letter or digit", id)
		}
		switch {
		case asciiAlphaNumeric(c), c == '.', c == '-', c == '_':
		default:
			return invalid("plugin id %q contains %q; allowed characters are letters, digits, '.', '-' and '_'", id, rune(c))
		}
	}
	first := id
	if index := strings.IndexByte(first, '.'); index >= 0 {
		first = first[:index]
	}
	if reservedWindowsNames[strings.ToUpper(first)] {
		return invalid("plugin id %q uses the Windows device name %q", id, first)
	}
	return nil
}

var reservedWindowsNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// validateVersion is strict semver shape: MAJOR.MINOR.PATCH with optional
// -prerelease and +build metadata. Versions are compared exactly during the
// process handshake, so a shape that cannot be trusted is refused early.
func validateVersion(version string) error {
	if version == "" {
		return invalid("plugin version is required")
	}
	if version != strings.TrimSpace(version) {
		return invalid("plugin version %q has surrounding whitespace", version)
	}
	if len(version) > MaxVersionLength {
		return invalid("plugin version %q is longer than %d bytes", version, MaxVersionLength)
	}
	core := version
	if index := strings.IndexByte(core, '+'); index >= 0 {
		if !validVersionIdentifiers(core[index+1:]) {
			return invalid("plugin version %q has invalid build metadata", version)
		}
		core = core[:index]
	}
	if index := strings.IndexByte(core, '-'); index >= 0 {
		if !validVersionIdentifiers(core[index+1:]) {
			return invalid("plugin version %q has an invalid prerelease part", version)
		}
		core = core[:index]
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return invalid("plugin version %q is not MAJOR.MINOR.PATCH", version)
	}
	for _, part := range parts {
		if part == "" {
			return invalid("plugin version %q has an empty numeric part", version)
		}
		if len(part) > 1 && part[0] == '0' {
			return invalid("plugin version %q has a leading zero in %q", version, part)
		}
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return invalid("plugin version %q has a non-numeric part %q", version, part)
			}
		}
	}
	return nil
}

func validVersionIdentifiers(text string) bool {
	if text == "" {
		return false
	}
	for _, part := range strings.Split(text, ".") {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			if !asciiAlphaNumeric(c) && c != '-' {
				return false
			}
		}
	}
	return true
}

func validateCapabilities(capabilities []string) error {
	seen := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		if err := validateCapabilityName(capability, "capability"); err != nil {
			return err
		}
		if _, duplicate := seen[capability]; duplicate {
			return invalid("capability %q is declared twice", capability)
		}
		seen[capability] = struct{}{}
	}
	return nil
}

func validateCapabilityName(name, kind string) error {
	if name == "" {
		return invalid("%s name is empty", kind)
	}
	if name != strings.TrimSpace(name) {
		return invalid("%s %q has surrounding whitespace", kind, name)
	}
	if len(name) > MaxCapabilityLength {
		return invalid("%s %q is longer than %d bytes", kind, name, MaxCapabilityLength)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if i == 0 && !asciiAlphaNumeric(c) {
			return invalid("%s %q must start with a letter or digit", kind, name)
		}
		switch {
		case asciiAlphaNumeric(c), c == '.', c == '-', c == '_', c == ':':
		default:
			return invalid("%s %q contains %q; allowed characters are letters, digits, '.', '-', '_' and ':'", kind, name, rune(c))
		}
	}
	return nil
}

func capabilityKey(capability, implementation string) string {
	return capability + "\x00" + implementation
}

func asciiAlphaNumeric(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidManifest, fmt.Sprintf(format, args...))
}
