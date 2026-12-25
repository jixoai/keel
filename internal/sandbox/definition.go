package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Kind is the sandbox kind. A host sandbox maps at least one host directory; a
// virtual sandbox maps none (the virtual shell's base is its only root); a root
// sandbox derives its mounts and host command rules from the deployment catalog.
type Kind string

// Sandbox kinds.
const (
	KindHost    Kind = "host"
	KindVirtual Kind = "virtual"
	KindRoot    Kind = "root"
)

// RuleMode is one rule's effect.
type RuleMode string

// Rule modes. A guardian rule intercepts the request and asks the owning Bot.
const (
	ModeAllow    RuleMode = "allow"
	ModeDeny     RuleMode = "deny"
	ModeGuardian RuleMode = "guardian"
)

// Mount is one device: a host directory exposed read-only at a sandbox path.
type Mount struct {
	// Point is the sandbox path (e.g. "/host"). Never "/" and never
	// "/workspace".
	Point string `json:"point"`
	// HostPath is the host directory. Absolute, existing, inside a configured
	// host root. Empty for a virtual sandbox. Validation replaces it with the
	// canonical (symlink-resolved) path it checked, so the stored definition and
	// the tenant-wide host-protection index (protection.go) agree on the device
	// the definition actually maps.
	HostPath string `json:"hostPath,omitempty"`
	// ReadOnly is always true in the virtual slice; a writable host device is
	// a later, separate decision.
	ReadOnly bool `json:"readOnly"`
}

// FileRule is one file rule. Path is a sandbox path prefix inside a mount; the
// rule applies to the path and everything below it. Alias (allow rules only)
// exposes the same host subtree at a second sandbox path.
type FileRule struct {
	Mode  RuleMode `json:"mode"`
	Path  string   `json:"path"`
	Alias string   `json:"alias,omitempty"`
}

// CommandRule is one command rule. A rule without Executable selects a gbash
// virtual registry command; a rule with Executable maps a host executable as an
// explicit host capability (Name is the sandbox command name). Alias (allow and
// guardian rules only) registers an additional name for the same command.
type CommandRule struct {
	Mode RuleMode `json:"mode"`
	Name string   `json:"name"`
	// Executable is an absolute host executable path for a mapped host command.
	// It must be inside a deployment-configured host executable root and outside
	// every forbidden root; an explicit host mapping is not part of the gbash
	// command registry. Empty selects the gbash virtual registry name in Name.
	Executable string `json:"executable,omitempty"`
	Alias      string `json:"alias,omitempty"`
}

// FilePolicy is the file rule set. Default is the decision for a path under a
// mount with no matching rule; "allow" is the grant implied by the mount.
type FilePolicy struct {
	Default RuleMode   `json:"default"`
	Rules   []FileRule `json:"rules,omitempty"`
}

// CommandPolicy is the command rule set. Default "deny" is whitelist mode (only
// named commands may execute); "allow" is blacklist mode (every registry name
// except the denied ones). Blacklist mode is a deliberate, acknowledged
// loosening: the registry also contains shells, archivers, spinners and
// schedulers (bash, sh, tar, dd, chmod, kill, ...), so a definition must set
// DefaultAllowAcknowledged to accept that risk.
type CommandPolicy struct {
	Default RuleMode      `json:"default"`
	Rules   []CommandRule `json:"rules,omitempty"`
	// DefaultAllowAcknowledged records that the definition author accepted the
	// blacklist-mode risk (the whole registry minus the deny rules exists).
	DefaultAllowAcknowledged bool `json:"defaultAllowAcknowledged,omitempty"`
}

// Quota is the resource envelope. CPU/memory/disk are declared and not
// enforced by the virtual slice (no processes, no writable device); the
// concurrency/command/output/timeout bounds are enforced.
type Quota struct {
	CPUMillis       int64 `json:"cpuMillis,omitempty"`
	MemoryBytes     int64 `json:"memoryBytes,omitempty"`
	DiskBytes       int64 `json:"diskBytes,omitempty"`
	MaxConcurrency  int   `json:"maxConcurrency,omitempty"`
	MaxCommandBytes int   `json:"maxCommandBytes,omitempty"`
	MaxOutputBytes  int   `json:"maxOutputBytes,omitempty"`
	RunTimeoutMS    int64 `json:"runTimeoutMs,omitempty"`
}

// Caller is the identity a sandbox action runs as. The tool backend resolves it
// from the session principal (never from model input); the HTTP surface reaches
// the service only through reads.
type Caller struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	BotID     string
	// SessionID is the session the action runs in. The model-facing tool always
	// fills it from the run scope; it is what lets a guardian request find the
	// owning (parent) Bot's session and what binds the decision answer to that
	// exact session. Zero is an unknown caller and fails the guardian closed.
	SessionID uuid.UUID
}

// Owner is who the sandbox was created by. The tenant scopes every lookup; the
// bot/account decides who may mutate and run it in the slice without relation
// tuples.
type Owner struct {
	TenantID  uuid.UUID `json:"tenantId"`
	BotID     string    `json:"botId,omitempty"`
	AccountID uuid.UUID `json:"accountId,omitempty"`
}

// Definition is one sandbox.
type Definition struct {
	ID                uuid.UUID         `json:"id"`
	Name              string            `json:"name"`
	Kind              Kind              `json:"kind"`
	Owner             Owner             `json:"owner"`
	Mounts            []Mount           `json:"mounts,omitempty"`
	Files             FilePolicy        `json:"files"`
	Commands          CommandPolicy     `json:"commands"`
	Env               map[string]string `json:"env,omitempty"`
	Quota             Quota             `json:"quota"`
	GuardianTimeoutMS int64             `json:"guardianTimeoutMs,omitempty"`
	Revision          int64             `json:"revision"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
}

// Summary is the list projection: it never carries ENV values (a definition's
// ENV names are settings, its values may be anything) and it includes the owner
// and the mount points so a settings page can render the definition. Host
// paths are deliberately omitted: an absolute host path names the deployment's
// filesystem layout (the storage root, a team share), so it is not something the
// tenant list surface should publish.
type Summary struct {
	ID                uuid.UUID `json:"id"`
	Name              string    `json:"name"`
	Kind              Kind      `json:"kind"`
	Owner             Owner     `json:"owner"`
	MountPoints       []string  `json:"mountPoints"`
	FileDefault       RuleMode  `json:"fileDefault"`
	FileRules         int       `json:"fileRules"`
	CommandDefault    RuleMode  `json:"commandDefault"`
	Commands          []string  `json:"commands"`
	EnvKeys           []string  `json:"envKeys"`
	Quota             Quota     `json:"quota"`
	GuardianTimeoutMS int64     `json:"guardianTimeoutMs"`
	Revision          int64     `json:"revision"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Defaults and bounds. They are part of the contract: a definition outside them
// is refused at create/update, never silently clamped except where noted.
const (
	DefaultMaxConcurrency    = 1
	DefaultMaxCommandBytes   = 8 << 10
	DefaultMaxOutputBytes    = 64 << 10
	DefaultRunTimeoutMS      = 15000
	DefaultGuardianTimeoutMS = 5000
	MaxMounts                = 8
	MaxFileRules             = 64
	MaxCommandRules          = 256
	MaxEnvEntries            = 32
	MaxEnvKeyBytes           = 128
	MaxEnvValueBytes         = 4 << 10
	MaxNameBytes             = 64
	MinRunTimeoutMS          = 100
	MaxRunTimeoutMS          = 120000
	MinGuardianTimeoutMS     = 50
	MaxGuardianTimeoutMS     = 60000
	MaxCommandBytesLimit     = 64 << 10
	MaxOutputBytesLimit      = 1 << 20
	MaxConcurrencyLimit      = 16
)

// reservedMountPoints are refused for every sandbox mount: "/" (the sandbox
// root belongs to gbash's layout and must never be the host root), the gbash
// layout paths, and the Bot workspace path (a workspace must never be mistaken
// for a sandbox device).
var reservedMountPoints = []string{"/", "/workspace", "/bin", "/usr/bin", "/tmp"}

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// isFilesystemRoot reports whether path is a filesystem root: "/" on POSIX and
// a drive root ("C:\") or UNC share root on Windows. A host device may never
// be a root: it would make every absolute path on the volume a legal mapping.
func isFilesystemRoot(candidate string) bool {
	candidate = filepath.Clean(candidate)
	if candidate == "/" || candidate == string(filepath.Separator) {
		return true
	}
	if volume := filepath.VolumeName(candidate); volume != "" {
		return candidate == volume+string(filepath.Separator)
	}
	return false
}

// reservedEnvKeys are refused in a definition's ENV: the shell and gbash own
// them, and a sandbox must not be able to redirect command resolution.
var reservedEnvKeys = map[string]bool{
	"PATH": true, "PWD": true, "OLDPWD": true, "SHELL": true, "IFS": true,
}

// Valid is the default applied to a definition before validation.
func (d *Definition) applyDefaults() {
	if d.Files.Default == "" {
		d.Files.Default = ModeAllow
	}
	if d.Commands.Default == "" {
		d.Commands.Default = ModeDeny
	}
	if d.Quota.MaxConcurrency <= 0 {
		d.Quota.MaxConcurrency = DefaultMaxConcurrency
	}
	if d.Quota.MaxCommandBytes <= 0 {
		d.Quota.MaxCommandBytes = DefaultMaxCommandBytes
	}
	if d.Quota.MaxOutputBytes <= 0 {
		d.Quota.MaxOutputBytes = DefaultMaxOutputBytes
	}
	if d.Quota.RunTimeoutMS <= 0 {
		d.Quota.RunTimeoutMS = DefaultRunTimeoutMS
	}
	if d.GuardianTimeoutMS <= 0 {
		d.GuardianTimeoutMS = DefaultGuardianTimeoutMS
	}
	if d.Kind == "" {
		// A definition that declares mounts is a host sandbox; one that does
		// not is virtual. Guessing the other way would refuse a valid host
		// definition with a confusing "virtual sandbox has mounts" error.
		if len(d.Mounts) > 0 {
			d.Kind = KindHost
		} else {
			d.Kind = KindVirtual
		}
	}
}

// Catalog is the deployment's validation context: which host roots a mount may
// name, which host executables a command may map, which roots are always
// forbidden, and which command names exist.
type Catalog struct {
	// HostRoots are the canonical absolute directories a host mount may map.
	// Empty refuses every host sandbox.
	HostRoots []string
	// ForbiddenRoots are canonical absolute directories a host mount or host
	// executable may never use (the layerfs/CAS root, the keel home). Checked
	// before HostRoots / HostExecutableRoots.
	ForbiddenRoots []string
	// HostExecutableRoots are canonical absolute directories a mapped host
	// executable may live in. Empty refuses every host command rule.
	HostExecutableRoots []string
	// HostCommandPaths maps a command name to a canonical host executable path
	// for the root sandbox template. It is derived from HostExecutableRoots at
	// catalog construction, so a root definition never invents a new binary.
	HostCommandPaths map[string]string
	// CommandNames is the gbash registry vocabulary a virtual command rule may
	// name.
	CommandNames []string
}

// NewCatalog canonicalizes the roots and the command vocabulary. A configured
// host root must exist (a missing one is a deployment error); a forbidden root
// may be missing (the CAS directory is created lazily), so it falls back to its
// absolute path. Host executable roots and root-template host commands are
// empty, so only virtual sandboxes and host-file views are possible.
func NewCatalog(hostRoots, forbiddenRoots, commandNames []string) (Catalog, error) {
	return NewCatalogWithHost(hostRoots, forbiddenRoots, nil, nil, commandNames)
}

// NewCatalogWithHost builds a catalog that also exposes explicit host command
// mapping. hostExecutableRoots is the deployment allowlist for mapped host
// executable paths; hostCommandNames are the command names the root sandbox
// template names the root sandbox resolves from those directories, in PATH
// order. Missing or non-executable candidates are skipped; an explicit host
// command rule outside hostExecutableRoots is refused.
func NewCatalogWithHost(hostRoots, forbiddenRoots, hostExecutableRoots, hostCommandNames, commandNames []string) (Catalog, error) {
	out := make([]string, 0, len(hostRoots))
	for _, root := range hostRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		// Check the literal root before Abs: on Windows "/" is not absolute, so
		// filepath.Abs("/") would silently become the current drive directory and
		// the root check below would never see it.
		if root == "/" || root == `\` {
			return Catalog{}, fmt.Errorf("sandbox: host root %q is a filesystem root; a whole-host mapping is not supported", root)
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return Catalog{}, fmt.Errorf("sandbox: resolve host root %q: %w", root, err)
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return Catalog{}, fmt.Errorf("sandbox: resolve host root %q: %w", root, err)
		}
		resolved = filepath.Clean(resolved)
		// A filesystem root would make every absolute path a legal host device;
		// a whole-host deployment is a separate decision, not a config value.
		if isFilesystemRoot(resolved) {
			return Catalog{}, fmt.Errorf("sandbox: host root %q is a filesystem root; a whole-host mapping is not supported", root)
		}
		out = append(out, resolved)
	}
	hosts := out
	forbidden := make([]string, 0, len(forbiddenRoots))
	for _, root := range forbiddenRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return Catalog{}, fmt.Errorf("sandbox: resolve forbidden root %q: %w", root, err)
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		forbidden = append(forbidden, filepath.Clean(abs))
	}
	execRoots := make([]string, 0, len(hostExecutableRoots))
	seenExec := make(map[string]bool, len(hostExecutableRoots))
	for _, root := range hostExecutableRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		resolved = filepath.Clean(resolved)
		info, err := os.Stat(resolved)
		if err != nil || !info.IsDir() || isFilesystemRoot(resolved) {
			continue
		}
		if seenExec[resolved] {
			continue
		}
		seenExec[resolved] = true
		execRoots = append(execRoots, resolved)
	}
	names := make([]string, 0, len(commandNames))
	seen := make(map[string]bool, len(commandNames))
	for _, name := range commandNames {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	catalog := Catalog{
		HostRoots:           hosts,
		ForbiddenRoots:      forbidden,
		HostExecutableRoots: execRoots,
		CommandNames:        names,
	}
	if catalog.HostCommandsSupported() && len(execRoots) > 0 {
		paths := make(map[string]string)
		for _, rawName := range hostCommandNames {
			name := strings.TrimSpace(rawName)
			if name == "" || !namePattern.MatchString(name) {
				continue
			}
			for _, dir := range execRoots {
				candidate := filepath.Join(dir, name)
				resolved, err := resolveExecutableCandidate(candidate)
				if err != nil {
					continue
				}
				if err := catalog.checkExecutableAllowed(resolved); err != nil {
					continue
				}
				paths[name] = resolved
				break
			}
		}
		catalog.HostCommandPaths = paths
	}
	return catalog, nil
}

// HostCommandsSupported reports whether this platform can execute mapped host
// commands. Windows/js share the virtual-host contract: a host mapping answers
// typed unsupported rather than a broken process launch.
func (c Catalog) HostCommandsSupported() bool {
	return hostCommandsSupported()
}

func hostCommandsSupported() bool {
	return runtime.GOOS != "windows" && runtime.GOOS != "js"
}

func (c Catalog) hasCommand(name string) bool {
	for _, candidate := range c.CommandNames {
		if candidate == name {
			return true
		}
	}
	return false
}

// Validate normalizes and validates a definition against the catalog. The
// returned definition is the normalized copy that may be stored; normalization
// never mutates the caller's slices or ENV map, and the stored definition never
// aliases them.
func (c Catalog) Validate(def Definition) (Definition, error) {
	out := def
	out.Mounts = append([]Mount(nil), def.Mounts...)
	out.Files.Rules = append([]FileRule(nil), def.Files.Rules...)
	out.Commands.Rules = append([]CommandRule(nil), def.Commands.Rules...)
	out.Env = cloneEnv(def.Env)
	out.applyDefaults()
	switch out.Kind {
	case KindHost:
	case KindVirtual:
	case KindRoot:
	default:
		return Definition{}, invalidf("kind %q is not host, virtual or root", out.Kind)
	}
	if err := validateName(out.Name, out.Kind); err != nil {
		return Definition{}, err
	}
	if out.Owner.TenantID == uuid.Nil {
		return Definition{}, invalidf("the definition has no tenant")
	}
	if out.Owner.BotID == "" && out.Owner.AccountID == uuid.Nil {
		return Definition{}, invalidf("the definition has no owner bot or account")
	}
	if out.Kind == KindRoot {
		if err := c.prepareRoot(&out); err != nil {
			return Definition{}, err
		}
	}
	if err := c.validateMounts(&out); err != nil {
		return Definition{}, err
	}
	if err := c.validateFiles(&out); err != nil {
		return Definition{}, err
	}
	if err := c.validateAliasRoots(out); err != nil {
		return Definition{}, err
	}
	if err := c.validateCommands(&out); err != nil {
		return Definition{}, err
	}
	if err := validateEnv(out.Env); err != nil {
		return Definition{}, err
	}
	if err := validateQuota(&out.Quota, &out.GuardianTimeoutMS); err != nil {
		return Definition{}, err
	}
	return out, nil
}

// prepareRoot fills the root sandbox from the deployment catalog. The root
// sandbox is the OS view: every configured host root is mapped read-only and
// every configured host command is an explicit allow rule. It never maps "/"
// and never invents a binary the catalog did not resolve, so a deployment with
// no host roots or no host commands refuses it with a typed denial.
func (c Catalog) prepareRoot(def *Definition) error {
	if len(def.Mounts) > 0 || len(def.Files.Rules) > 0 || len(def.Commands.Rules) > 0 {
		return invalidf("a root sandbox derives its mounts and rules from the deployment catalog; do not supply mounts, file rules or command rules")
	}
	if !c.HostCommandsSupported() {
		return errorf(CodeUnsupported, "host commands are unsupported on this platform")
	}
	if len(c.HostRoots) == 0 {
		return errorf(CodeHostRootDenied, "this deployment exposes no host roots; a root sandbox cannot be created")
	}
	if len(c.HostCommandPaths) == 0 {
		return errorf(CodeHostCommandDenied, "this deployment exposes no mapped host commands; a root sandbox cannot be created")
	}
	mounts := make([]Mount, 0, len(c.HostRoots))
	for index, root := range c.HostRoots {
		point := "/host"
		if len(c.HostRoots) > 1 {
			point = fmt.Sprintf("/host/%d", index+1)
		}
		mounts = append(mounts, Mount{Point: point, HostPath: root, ReadOnly: true})
	}
	names := make([]string, 0, len(c.HostCommandPaths))
	for name := range c.HostCommandPaths {
		names = append(names, name)
	}
	sort.Strings(names)
	rules := make([]CommandRule, 0, len(names))
	for _, name := range names {
		rules = append(rules, CommandRule{
			Mode:       ModeAllow,
			Name:       name,
			Executable: c.HostCommandPaths[name],
		})
	}
	def.Mounts = mounts
	def.Files = FilePolicy{Default: ModeAllow}
	def.Commands = CommandPolicy{Default: ModeDeny, Rules: rules}
	return nil
}

func validateName(name string, kind Kind) error {
	if name != strings.TrimSpace(name) {
		return invalidf("the sandbox name must not have surrounding whitespace")
	}
	if !namePattern.MatchString(name) {
		return invalidf("name %q must match ^[a-z][a-z0-9_-]{0,63}$", name)
	}
	if name == "root" && kind != KindRoot {
		return invalidf("the name %q is reserved for the root sandbox kind", name)
	}
	if kind == KindRoot && name != "root" {
		return invalidf("a root sandbox must be named \"root\"")
	}
	return nil
}

func (c Catalog) validateMounts(def *Definition) error {
	if def.Kind == KindVirtual {
		if len(def.Mounts) > 0 {
			return invalidf("a virtual sandbox must not declare mounts")
		}
		return nil
	}
	if len(def.Mounts) == 0 {
		return invalidf("a host sandbox needs at least one mount")
	}
	if len(def.Mounts) > MaxMounts {
		return invalidf("a sandbox allows at most %d mounts", MaxMounts)
	}
	for index := range def.Mounts {
		mount := &def.Mounts[index]
		mount.Point = strings.TrimSpace(mount.Point)
		if mount.Point == "" {
			mount.Point = "/host"
		}
		if !strings.HasPrefix(mount.Point, "/") {
			return invalidf("mount %d: point %q is not absolute", index, mount.Point)
		}
		mount.Point = path.Clean(mount.Point)
		for _, reserved := range reservedMountPoints {
			if mount.Point == reserved || strings.HasPrefix(mount.Point, reserved+"/") {
				return invalidf("mount %d: point %q is reserved (workspace, sandbox layout or root)", index, mount.Point)
			}
		}
		if !mount.ReadOnly {
			return invalidf("mount %d: readOnly must be true; a writable host device is a separate, higher-risk decision", index)
		}
		resolved, err := c.validateHostPath(index, mount.HostPath)
		if err != nil {
			return err
		}
		// Store the canonical root. The run re-resolves it against the catalog
		// (ResolveDeviceRoot) to catch a directory swapped for a symlink after
		// create; the stored value is the device identity later rules and the
		// protection index are expressed against.
		mount.HostPath = resolved
		for previous := 0; previous < index; previous++ {
			other := def.Mounts[previous].Point
			if mount.Point == other || strings.HasPrefix(mount.Point, other+"/") || strings.HasPrefix(other, mount.Point+"/") {
				return invalidf("mount %d: point %q overlaps mount %q", index, mount.Point, other)
			}
		}
	}
	return nil
}

func (c Catalog) validateHostPath(index int, hostPath string) (string, error) {
	hostPath = strings.TrimSpace(hostPath)
	if hostPath == "" {
		return "", invalidf("mount %d: a host sandbox mount needs hostPath", index)
	}
	if !filepath.IsAbs(hostPath) {
		return "", invalidf("mount %d: hostPath %q is not absolute", index, hostPath)
	}
	hostPath = filepath.Clean(hostPath)
	if isFilesystemRoot(hostPath) {
		return "", invalidf("mount %d: a filesystem root may not be mapped into a sandbox", index)
	}
	resolved, err := filepath.EvalSymlinks(hostPath)
	if err != nil {
		return "", invalidf("mount %d: hostPath %q is not resolvable: %v", index, hostPath, err)
	}
	resolved = filepath.Clean(resolved)
	if isFilesystemRoot(resolved) {
		return "", invalidf("mount %d: hostPath %q resolves to a filesystem root, which may not be mapped", index, hostPath)
	}
	if err := c.checkRootAllowed(resolved); err != nil {
		if typed, ok := err.(*Error); ok {
			return "", &Error{Code: typed.Code, Message: fmt.Sprintf("mount %d: %s", index, typed.Message)}
		}
		return "", err
	}
	return resolved, nil
}

// checkRootAllowed is the containment check for one canonical host directory: it
// must not overlap a forbidden root and must be inside a configured host root.
// It is exported to the runner as resolveDeviceRoot so the same checks run at
// execution time, not only at create time (a device directory can be swapped for
// a symlink after the definition was accepted).
func (c Catalog) checkRootAllowed(resolved string) error {
	resolved = filepath.Clean(resolved)
	for _, forbidden := range c.ForbiddenRoots {
		if pathWithin(resolved, forbidden) || pathWithin(forbidden, resolved) {
			return errorf(CodeHostRootDenied, "hostPath %q overlaps a forbidden root (%q)", resolved, forbidden)
		}
	}
	for _, root := range c.HostRoots {
		if pathWithin(resolved, root) {
			return nil
		}
	}
	if len(c.HostRoots) == 0 {
		return errorf(CodeHostRootDenied, "this deployment exposes no host roots; a host sandbox cannot be created")
	}
	return errorf(CodeHostRootDenied, "hostPath %q is outside every configured host root", resolved)
}

// resolveExecutableCandidate canonicalizes one executable candidate and checks
// that it is a regular executable file. Containment is checked separately so
// catalog scanning can reuse the same file checks.
func resolveExecutableCandidate(candidate string) (string, error) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return "", invalidf("a host command needs an executable path")
	}
	if !filepath.IsAbs(candidate) {
		return "", invalidf("executable %q is not absolute", candidate)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(candidate))
	if err != nil {
		return "", invalidf("executable %q is not resolvable: %v", candidate, err)
	}
	resolved = filepath.Clean(resolved)
	info, err := os.Stat(resolved)
	if err != nil {
		return "", invalidf("executable %q: %v", candidate, err)
	}
	if !info.Mode().IsRegular() {
		return "", invalidf("executable %q is not a regular file", candidate)
	}
	if info.Mode()&0o111 == 0 {
		return "", invalidf("executable %q is not executable", candidate)
	}
	return resolved, nil
}

// checkExecutableAllowed enforces the deployment containment for a canonical
// executable path: outside every forbidden root and inside a configured host
// executable root. No roots configured refuses every host command mapping.
func (c Catalog) checkExecutableAllowed(resolved string) error {
	resolved = filepath.Clean(resolved)
	for _, forbidden := range c.ForbiddenRoots {
		if pathWithin(resolved, forbidden) {
			return errorf(CodeHostCommandDenied, "executable %q overlaps a forbidden root (%q)", resolved, forbidden)
		}
	}
	if len(c.HostExecutableRoots) == 0 {
		return errorf(CodeHostCommandDenied, "this deployment exposes no host command roots; a host executable cannot be mapped")
	}
	for _, root := range c.HostExecutableRoots {
		if pathWithin(resolved, root) {
			return nil
		}
	}
	return errorf(CodeHostCommandDenied, "executable %q is outside every configured host command root", resolved)
}

// ResolveExecutable canonicalizes a mapped host executable and applies the
// same containment checks as a device root: absolute, resolvable, regular,
// executable, outside forbidden roots, inside a configured host executable
// root. Every run calls it again for every mapped command before the session
// is built, so a binary swapped for a symlink after create is refused.
func (c Catalog) ResolveExecutable(candidate string) (string, error) {
	if !c.HostCommandsSupported() {
		return "", errorf(CodeUnsupported, "host commands are unsupported on this platform")
	}
	resolved, err := resolveExecutableCandidate(candidate)
	if err != nil {
		return "", err
	}
	if err := c.checkExecutableAllowed(resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// ResolveDeviceRoot canonicalizes a device directory and re-applies the
// deployment's containment checks. Every run calls it for every mount (including
// alias roots) before the shell is built: create-time validation alone cannot
// see a directory that was replaced by a symlink afterwards.
func (c Catalog) ResolveDeviceRoot(hostPath string) (string, error) {
	hostPath = strings.TrimSpace(hostPath)
	if hostPath == "" {
		return "", errorf(CodeHostRootDenied, "a host device has no root")
	}
	abs, err := filepath.Abs(hostPath)
	if err != nil {
		return "", errorf(CodeHostRootDenied, "resolve host device %q: %v", hostPath, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errorf(CodeHostRootDenied, "host device %q is not resolvable at run time: %v", hostPath, err)
	}
	resolved = filepath.Clean(resolved)
	if isFilesystemRoot(resolved) {
		return "", errorf(CodeHostRootDenied, "host device %q resolves to a filesystem root", hostPath)
	}
	if err := c.checkRootAllowed(resolved); err != nil {
		if typed, ok := err.(*Error); ok {
			typed.Message = "mount " + hostPath + ": " + typed.Message
			return "", typed
		}
		return "", err
	}
	return resolved, nil
}

// validateAliasRoots applies the mount containment checks to the host subtree
// each alias exposes. An alias is a second device view, so its host root must be
// canonicalized and checked exactly like a declared mount: an allow rule
// pointing into a directory that is (or has become) a symlink into a forbidden
// root would otherwise turn the alias into a read hole.
func (c Catalog) validateAliasRoots(def Definition) error {
	for _, mount := range def.aliasMounts() {
		if _, err := c.ResolveDeviceRoot(mount.HostPath); err != nil {
			if typed, ok := err.(*Error); ok {
				return &Error{Code: typed.Code, Message: "alias " + mount.Point + ": " + typed.Message}
			}
			return err
		}
	}
	return nil
}

func pathWithin(candidate, root string) bool {
	candidate = filepath.Clean(candidate)
	root = filepath.Clean(root)
	if candidate == root {
		return true
	}
	return strings.HasPrefix(candidate, root+string(filepath.Separator))
}

func (c Catalog) validateFiles(def *Definition) error {
	if def.Kind == KindVirtual && (len(def.Files.Rules) > 0) {
		return invalidf("a virtual sandbox has no devices, so it cannot declare file rules")
	}
	if def.Files.Default != ModeAllow && def.Files.Default != ModeDeny {
		return invalidf("files.default must be allow or deny")
	}
	if len(def.Files.Rules) > MaxFileRules {
		return invalidf("a sandbox allows at most %d file rules", MaxFileRules)
	}
	for index := range def.Files.Rules {
		rule := &def.Files.Rules[index]
		switch rule.Mode {
		case ModeAllow, ModeDeny, ModeGuardian:
		default:
			return invalidf("file rule %d: mode %q is not allow, deny or guardian", index, rule.Mode)
		}
		rule.Path = strings.TrimSpace(rule.Path)
		if !strings.HasPrefix(rule.Path, "/") {
			return invalidf("file rule %d: path %q is not absolute", index, rule.Path)
		}
		rule.Path = path.Clean(rule.Path)
		if !def.hasMountFor(rule.Path) {
			return invalidf("file rule %d: path %q is not inside a declared mount", index, rule.Path)
		}
		rule.Alias = strings.TrimSpace(rule.Alias)
		if rule.Alias == "" {
			continue
		}
		if rule.Mode != ModeAllow {
			return invalidf("file rule %d: an alias is only meaningful on an allow rule", index)
		}
		if !strings.HasPrefix(rule.Alias, "/") {
			return invalidf("file rule %d: alias %q is not absolute", index, rule.Alias)
		}
		rule.Alias = path.Clean(rule.Alias)
		for _, reserved := range reservedMountPoints {
			if rule.Alias == reserved || strings.HasPrefix(rule.Alias, reserved+"/") {
				return invalidf("file rule %d: alias %q is reserved", index, rule.Alias)
			}
		}
		if def.hasMountFor(rule.Alias) {
			return invalidf("file rule %d: alias %q collides with a mount", index, rule.Alias)
		}
		// An alias that is an ANCESTOR of a declared mount is just as invalid as
		// one inside it. The bridge refuses nested mount points, and the rule
		// evaluator translates every alias-prefixed path (including the declared
		// mount itself) back to the alias source, so a guardian/deny rule on the
		// declared path would be silently skipped at run time. Refuse at create
		// instead of failing at the first run.
		for _, mount := range def.Mounts {
			if pathWithin(mount.Point, rule.Alias) {
				return invalidf("file rule %d: alias %q is an ancestor of the mount point %q; an alias may not nest with a declared mount", index, rule.Alias, mount.Point)
			}
		}
		// Two aliases must not nest either: the bridge materializes each alias as
		// its own mount, and overlapping mount points are refused there at run time
		// (sandbox_invalid). Refuse the definition instead of accepting one that
		// can never run.
		for otherIndex, other := range def.Files.Rules {
			if otherIndex == index || other.Alias == "" || other.Mode != ModeAllow {
				continue
			}
			otherAlias := path.Clean(other.Alias)
			if rule.Alias == otherAlias || pathWithin(rule.Alias, otherAlias) || pathWithin(otherAlias, rule.Alias) {
				return invalidf("file rule %d: alias %q overlaps alias %q from file rule %d", index, rule.Alias, other.Alias, otherIndex)
			}
		}
		// A deny or guardian rule under the aliased subtree would be bypassed by
		// the alias: the alias becomes its own mount, so the original path rule
		// would never match the alias path. The alias must therefore not overlap
		// a protected subtree at all.
		for otherIndex, other := range def.Files.Rules {
			if otherIndex == index || (other.Mode != ModeDeny && other.Mode != ModeGuardian) {
				continue
			}
			if pathWithin(other.Path, rule.Path) || pathWithin(rule.Path, other.Path) {
				return invalidf("file rule %d: alias %q would bypass the %s rule at %q", index, rule.Alias, other.Mode, other.Path)
			}
		}
	}
	return nil
}

func (d Definition) hasMountFor(target string) bool {
	for _, mount := range d.Mounts {
		if target == mount.Point || strings.HasPrefix(target, mount.Point+"/") {
			return true
		}
	}
	return false
}

func (c Catalog) validateCommands(def *Definition) error {
	if def.Commands.Default != ModeAllow && def.Commands.Default != ModeDeny {
		return invalidf("commands.default must be allow or deny")
	}
	if len(def.Commands.Rules) > MaxCommandRules {
		return invalidf("a sandbox allows at most %d command rules", MaxCommandRules)
	}
	if def.Commands.Default == ModeDeny {
		usable := false
		for _, rule := range def.Commands.Rules {
			if rule.Mode != ModeDeny {
				usable = true
				break
			}
		}
		if !usable {
			return invalidf("a sandbox with commands.default=deny needs at least one allow or guardian command rule")
		}
	} else if !def.Commands.DefaultAllowAcknowledged {
		// Blacklist mode exposes the whole registry minus the deny rules, and the
		// registry includes shells (bash, sh), archivers and schedulers (tar, dd),
		// permission tools (chmod) and signals (kill). That is a deliberate
		// loosening, so it needs an explicit acknowledgement rather than a default.
		return invalidf("commands.default=allow exposes the whole registry (bash, tar, dd, chmod, kill, ...); set defaultAllowAcknowledged to accept it, or use allow rules with commands.default=deny")
	}
	seenNames := make(map[string]bool, len(def.Commands.Rules))
	seenAliases := make(map[string]bool, len(def.Commands.Rules))
	allNames := make(map[string]bool, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		allNames[strings.TrimSpace(rule.Name)] = true
	}
	for index := range def.Commands.Rules {
		rule := &def.Commands.Rules[index]
		switch rule.Mode {
		case ModeAllow, ModeDeny, ModeGuardian:
		default:
			return invalidf("command rule %d: mode %q is not allow, deny or guardian", index, rule.Mode)
		}
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.Name == "" {
			return invalidf("command rule %d: name is empty", index)
		}
		rule.Executable = strings.TrimSpace(rule.Executable)
		if rule.Executable != "" {
			if def.Kind == KindVirtual {
				return invalidf("command rule %d: a virtual sandbox cannot map a host executable", index)
			}
			if rule.Mode == ModeDeny {
				return invalidf("command rule %d: a deny rule does not map a host executable", index)
			}
			if !namePattern.MatchString(rule.Name) {
				return invalidf("command rule %d: host command name %q is not a valid command name", index, rule.Name)
			}
			resolved, err := c.ResolveExecutable(rule.Executable)
			if err != nil {
				if typed, ok := err.(*Error); ok {
					return &Error{Code: typed.Code, Message: fmt.Sprintf("command rule %d: %s", index, typed.Message)}
				}
				return err
			}
			rule.Executable = resolved
		} else if !c.hasCommand(rule.Name) {
			return invalidf("command rule %d: %q is not a gbash registry command", index, rule.Name)
		}
		if seenNames[rule.Name] {
			return invalidf("command rule %d: duplicate rule for %q", index, rule.Name)
		}
		seenNames[rule.Name] = true
		rule.Alias = strings.TrimSpace(rule.Alias)
		if rule.Alias == "" {
			continue
		}
		if rule.Mode == ModeDeny {
			return invalidf("command rule %d: a deny rule cannot alias %q", index, rule.Name)
		}
		if rule.Mode == ModeGuardian {
			// A guardian rule must be the only name for its command: an alias is a
			// second registry name, and interception keyed on one name while the
			// other executes is exactly the bypass this rule exists to prevent.
			return invalidf("command rule %d: a guardian rule cannot alias %q; guardian rules cover the command identity", index, rule.Name)
		}
		if !namePattern.MatchString(rule.Alias) {
			return invalidf("command rule %d: alias %q is not a valid command name", index, rule.Alias)
		}
		if rule.Alias == rule.Name {
			return invalidf("command rule %d: alias %q repeats the command name", index, rule.Alias)
		}
		if c.hasCommand(rule.Alias) {
			return invalidf("command rule %d: alias %q shadows a registry command", index, rule.Alias)
		}
		if seenAliases[rule.Alias] || allNames[rule.Alias] || seenNames[rule.Alias] {
			return invalidf("command rule %d: alias %q is already used", index, rule.Alias)
		}
		seenAliases[rule.Alias] = true
	}
	return nil
}

// cloneEnv copies a definition's ENV so the stored definition never aliases the
// caller's map.
func cloneEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for key, value := range env {
		out[key] = value
	}
	return out
}

func validateEnv(env map[string]string) error {
	if len(env) > MaxEnvEntries {
		return invalidf("a sandbox allows at most %d ENV entries", MaxEnvEntries)
	}
	for key, value := range env {
		if !envKeyPattern.MatchString(key) || len(key) > MaxEnvKeyBytes {
			return invalidf("ENV key %q is not a valid variable name", key)
		}
		if reservedEnvKeys[key] || strings.HasPrefix(key, "LD_") {
			return invalidf("ENV key %q is reserved by the shell", key)
		}
		if strings.ContainsAny(value, "\x00\n\r") || len(value) > MaxEnvValueBytes {
			return invalidf("ENV %s has an invalid value", key)
		}
	}
	return nil
}

func validateQuota(quota *Quota, guardianTimeoutMS *int64) error {
	if quota.CPUMillis < 0 || quota.MemoryBytes < 0 || quota.DiskBytes < 0 {
		return invalidf("quota CPU/memory/disk must not be negative")
	}
	if quota.MaxConcurrency < 1 || quota.MaxConcurrency > MaxConcurrencyLimit {
		return invalidf("quota.maxConcurrency must be 1..%d", MaxConcurrencyLimit)
	}
	if quota.MaxCommandBytes < 1 || quota.MaxCommandBytes > MaxCommandBytesLimit {
		return invalidf("quota.maxCommandBytes must be 1..%d", MaxCommandBytesLimit)
	}
	if quota.MaxOutputBytes < 1 || quota.MaxOutputBytes > MaxOutputBytesLimit {
		return invalidf("quota.maxOutputBytes must be 1..%d", MaxOutputBytesLimit)
	}
	if quota.RunTimeoutMS < MinRunTimeoutMS || quota.RunTimeoutMS > MaxRunTimeoutMS {
		return invalidf("quota.runTimeoutMs must be %d..%d", MinRunTimeoutMS, MaxRunTimeoutMS)
	}
	if *guardianTimeoutMS < MinGuardianTimeoutMS || *guardianTimeoutMS > MaxGuardianTimeoutMS {
		return invalidf("guardianTimeoutMs must be %d..%d", MinGuardianTimeoutMS, MaxGuardianTimeoutMS)
	}
	return nil
}

// sandboxBuiltins is the CLOSED set of shell builtins a sandbox may execute.
// Everything not listed is denied, because the interpreter's builtin vocabulary
// is much larger than a sandbox's intent:
//
//   - `source`/`.` read and execute a file through the shell (host content
//     becomes code, and its file reads are not policy-gated the way a command's
//     are);
//   - `eval`, `exec`, `builtin`, `command`, `enable`, `alias`, `unalias` are
//     dispatch/expansion escapes;
//   - `ulimit`, `trap`, `wait`, `times`, `shopt`, `hash` are process/shell
//     state controls with no sandbox meaning;
//   - `mapfile`/`readarray` read files into variables wholesale.
//
// The set is deliberately small and explicit: control flow, printing, variable
// state, and the predicates a script needs. `echo` and `printf` are here so a
// script can report its own state; a guardian or deny command rule on them still
// wins (see commandRulesForBuiltin).
var sandboxBuiltins = map[string]bool{
	":": true, "[": true, "true": true, "false": true, "test": true,
	"echo": true, "printf": true, "pwd": true,
	"break": true, "continue": true, "exit": true, "return": true,
	"shift": true, "set": true, "unset": true, "export": true, "readonly": true,
	"local": true, "declare": true, "typeset": true,
	"read": true, "cd": true, "type": true,
}

// builtinRuleName maps a builtin to the name a command rule uses for it. The
// rule vocabulary is the gbash registry's, so a predicate builtin is matched
// through its registry spelling when one exists; otherwise the builtin name
// itself is the rule name.
func builtinRuleName(name string) string { return name }

// commandView is the session's exact command set: the registry names the view
// keeps, plus the builtins the sandbox allows. It is computed from the rules,
// not from a per-command callback, so the shell's own `command -v` is truthful.
func (d Definition) commandView(catalog []string) []string {
	denied := make(map[string]bool, len(d.Commands.Rules))
	named := make(map[string]bool, len(d.Commands.Rules))
	for _, rule := range d.Commands.Rules {
		if rule.Mode == ModeDeny {
			denied[rule.Name] = true
			continue
		}
		named[rule.Name] = true
	}
	view := make([]string, 0, len(named)+len(d.Commands.Rules))
	seen := make(map[string]bool, len(named)+len(d.Commands.Rules))
	add := func(name string) {
		if name == "" || denied[name] || seen[name] {
			return
		}
		seen[name] = true
		view = append(view, name)
	}
	if d.Commands.Default == ModeDeny {
		for name := range named {
			add(name)
		}
		// Builtins that gbash rewrites to registry commands (echo, read, set,
		// export, ...) are dispatched through the command path, so the command
		// view is what gates them; they enter it only when a rule names them
		// (builtinView below applies the same rule to the pure builtins). A
		// whitelist means what it says: an unnamed builtin does not exist.
		for name := range sandboxBuiltins {
			if denied[name] || !catalogHas(catalog, name) {
				continue
			}
			if named[name] {
				add(name)
			}
		}
		return view
	}
	for _, name := range catalog {
		add(name)
	}
	// Blacklist mode keeps the whole virtual registry minus denials. Explicitly
	// mapped host commands are added at their declared names; a host mapping must
	// be declared, it is never implied by the blacklist default.
	for _, rule := range d.Commands.Rules {
		if rule.Executable != "" && rule.Mode != ModeDeny {
			add(rule.Name)
		}
	}
	return view
}

func catalogHas(catalog []string, name string) bool {
	for _, candidate := range catalog {
		if candidate == name {
			return true
		}
	}
	return false
}

// builtinView is the builtin set the run installs: the closed sandbox set minus
// any explicit deny rule. In blacklist mode a deny rule must still remove a
// builtin, so the set is always expressed here rather than left implicit.
func (d Definition) builtinView() map[string]bool {
	denied := make(map[string]bool, len(d.Commands.Rules))
	named := make(map[string]bool, len(d.Commands.Rules))
	for _, rule := range d.Commands.Rules {
		if rule.Mode == ModeDeny {
			denied[rule.Name] = true
			continue
		}
		named[rule.Name] = true
	}
	out := make(map[string]bool, len(sandboxBuiltins))
	for name := range sandboxBuiltins {
		if denied[name] {
			continue
		}
		switch d.Commands.Default {
		case ModeDeny:
			// Whitelist: a builtin must be named, except the pure no-ops that
			// `&&`/`||`/`if` and a script's own control flow depend on. They have no
			// argument surface and no reach of their own.
			if named[name] || name == ":" || name == "true" || name == "false" {
				out[name] = true
			}
		default:
			out[name] = true
		}
	}
	return out
}

// commandAliases are the (alias -> target) pairs the bridge registers.
func (d Definition) commandAliases() map[string]string {
	out := make(map[string]string, len(d.Commands.Rules))
	for _, rule := range d.Commands.Rules {
		if rule.Alias == "" || rule.Mode == ModeDeny {
			continue
		}
		out[rule.Alias] = rule.Name
	}
	return out
}

// hostExecutables are the (command name -> canonical executable path) pairs the
// run injects into the session registry. An alias forwards to its target, so
// only target names are injected.
func (d Definition) hostExecutables() map[string]string {
	out := make(map[string]string, len(d.Commands.Rules))
	for _, rule := range d.Commands.Rules {
		if rule.Mode == ModeDeny || rule.Executable == "" {
			continue
		}
		out[rule.Name] = rule.Executable
	}
	return out
}

// guardianCommands is the set of command names that must be intercepted.
func (d Definition) guardianCommands() map[string]bool {
	out := make(map[string]bool, len(d.Commands.Rules))
	for _, rule := range d.Commands.Rules {
		if rule.Mode == ModeGuardian {
			out[rule.Name] = true
		}
	}
	return out
}

// guardianPaths are the file path prefixes that must be intercepted.
func (d Definition) guardianPaths() []string {
	out := make([]string, 0, len(d.Files.Rules))
	for _, rule := range d.Files.Rules {
		if rule.Mode == ModeGuardian {
			out = append(out, rule.Path)
		}
	}
	return out
}

// denyPaths are the file path prefixes the file policy denies.
func (d Definition) denyPaths() []string {
	out := make([]string, 0, len(d.Files.Rules))
	for _, rule := range d.Files.Rules {
		if rule.Mode == ModeDeny {
			out = append(out, rule.Path)
		}
	}
	return out
}

// allowPaths are the file path prefixes the file policy explicitly allows.
func (d Definition) allowPaths() []string {
	out := make([]string, 0, len(d.Files.Rules))
	for _, rule := range d.Files.Rules {
		if rule.Mode == ModeAllow {
			out = append(out, rule.Path)
		}
	}
	return out
}

func (d Definition) guardianTimeout() time.Duration {
	timeout := d.GuardianTimeoutMS
	if timeout <= 0 {
		timeout = DefaultGuardianTimeoutMS
	}
	return time.Duration(timeout) * time.Millisecond
}

// mountFor returns the mount that owns target, if any.
// declaredMountFor returns the DECLARED mount that owns target (alias mounts are
// not considered).
func (d Definition) declaredMountFor(target string) (Mount, bool) {
	for _, mount := range d.Mounts {
		if target == mount.Point || strings.HasPrefix(target, mount.Point+"/") {
			return mount, true
		}
	}
	return Mount{}, false
}

// mountFor returns the mount that owns target, if any, including an alias mount.
func (d Definition) mountFor(target string) (Mount, bool) {
	for _, mount := range d.effectiveMounts() {
		if target == mount.Point || strings.HasPrefix(target, mount.Point+"/") {
			return mount, true
		}
	}
	return Mount{}, false
}

// aliasMounts are the additional read-only mounts created by file aliases: an
// allow rule's subtree exposed at its alias path. The host subtree is resolved
// from the owning mount at run time.
func (d Definition) aliasMounts() []Mount {
	out := make([]Mount, 0, len(d.Files.Rules))
	for _, rule := range d.Files.Rules {
		if rule.Alias == "" || rule.Mode != ModeAllow {
			continue
		}
		// Resolve against the DECLARED mounts only: aliasMounts is itself part of
		// effectiveMounts, so going through mountFor here would recurse.
		mount, ok := d.declaredMountFor(rule.Path)
		if !ok {
			continue
		}
		out = append(out, Mount{
			Point:    rule.Alias,
			HostPath: hostSubtree(mount, rule.Path),
			ReadOnly: true,
		})
	}
	return out
}

// hostSubtree maps a sandbox path under mount to the host directory it names.
func hostSubtree(mount Mount, target string) string {
	rel := strings.TrimPrefix(target, mount.Point)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return mount.HostPath
	}
	return filepath.Join(mount.HostPath, filepath.FromSlash(rel))
}

// owns reports whether caller may mutate or run the definition.
func (d Definition) owns(caller Caller) bool {
	if d.Owner.TenantID != caller.TenantID {
		return false
	}
	if d.Owner.BotID != "" && d.Owner.BotID == caller.BotID {
		return true
	}
	if d.Owner.AccountID != uuid.Nil && d.Owner.AccountID == caller.AccountID {
		return true
	}
	return false
}

// ErrNoOwner is the typed refusal for a caller without any owner identity.
var ErrNoOwner = errors.New("sandbox: the caller has no bot or account identity")

func invalidf(format string, args ...any) error {
	return errorf(CodeInvalid, format, args...)
}
