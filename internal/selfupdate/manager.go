// The update service state machine behind the settings API.
//
// One Manager serializes check/apply, owns the bounded progress snapshot the
// UI polls, and persists mirror/manifest settings. The updater itself stays
// transport-only; this layer is what a product surface sees.
package selfupdate

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// State is the update lifecycle a client renders.
type State string

const (
	StateIdle            State = "idle"
	StateChecking        State = "checking"
	StateAvailable       State = "available"
	StateUpToDate        State = "up-to-date"
	StateDownloading     State = "downloading"
	StateVerifying       State = "verifying"
	StateStaging         State = "staging"
	StateInstalling      State = "installing"
	StateStaged          State = "staged"
	StateRestartRequired State = "restart-required"
	StateError           State = "error"
)

// ErrBusy reports that another check/apply is still running.
var ErrBusy = errors.New("selfupdate: an update operation is already running")

// Status is the client-visible snapshot.
type Status struct {
	State           State      `json:"state"`
	Current         string     `json:"current"`
	Latest          string     `json:"latest,omitempty"`
	Channel         string     `json:"channel"`
	Prerelease      bool       `json:"prerelease,omitempty"`
	Notes           string     `json:"notes,omitempty"`
	Assets          []Asset    `json:"assets,omitempty"`
	AssetStem       string     `json:"assetStem,omitempty"`
	CanInstall      bool       `json:"canInstall"`
	UpdateAvailable bool       `json:"updateAvailable"`
	MirrorURL       string     `json:"mirrorUrl"`
	ManifestURL     string     `json:"manifestUrl"`
	Progress        *Progress  `json:"progress,omitempty"`
	Staged          bool       `json:"staged"`
	Installed       bool       `json:"installed"`
	RestartRequired bool       `json:"restartRequired"`
	Error           string     `json:"error,omitempty"`
	CheckedAt       *time.Time `json:"checkedAt,omitempty"`
}

// Manager serializes operations and owns the persisted settings.
type Manager struct {
	mu      sync.Mutex
	opts    Options
	updater *Updater
	status  Status
	busy    bool
}

// NewManager builds a manager over one updater configuration. A corrupt
// settings file is reported in Status.Error but does not block checks.
func NewManager(opts Options) *Manager {
	m := &Manager{opts: opts}
	opts.Progress = m.reportProgress
	opts.OnStage = m.reportStage
	m.opts = opts
	m.updater = New(opts)
	m.status = Status{
		State:       StateIdle,
		Current:     strings.TrimPrefix(strings.TrimSpace(opts.CurrentVersion), "v"),
		Channel:     string(m.updater.EffectiveChannel()),
		MirrorURL:   m.updater.EffectiveMirrorURL(),
		ManifestURL: m.updater.EffectiveManifestURL(),
	}
	if err := m.updater.SettingsError(); err != nil {
		m.status.Error = err.Error()
	}
	return m
}

// Status returns a copy of the current snapshot.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneStatus(m.status)
}

// Settings returns the persisted settings in force.
func (m *Manager) Settings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updater.Settings()
}

// Check discovers the latest release. It refuses to run concurrently with
// another operation.
func (m *Manager) Check(ctx context.Context) (Status, error) {
	m.mu.Lock()
	if m.busy {
		status := cloneStatus(m.status)
		m.mu.Unlock()
		return status, ErrBusy
	}
	m.busy = true
	m.status.State = StateChecking
	m.status.Error = ""
	m.status.Progress = nil
	m.mu.Unlock()

	result, err := m.updater.Check(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy = false
	m.mergeResult(result)
	if err != nil {
		m.status.State = StateError
		m.status.Error = err.Error()
		return cloneStatus(m.status), err
	}
	m.status.Progress = nil
	m.status.Staged = false
	m.status.Installed = false
	m.status.RestartRequired = false
	now := time.Now().UTC()
	m.status.CheckedAt = &now
	if result.UpdateAvailable {
		m.status.State = StateAvailable
	} else {
		m.status.State = StateUpToDate
	}
	return cloneStatus(m.status), nil
}

// Apply downloads, verifies, stages and replaces the binary. It reports the
// terminal state through Status as well as the returned error.
func (m *Manager) Apply(ctx context.Context) (Status, error) {
	m.mu.Lock()
	if m.busy {
		status := cloneStatus(m.status)
		m.mu.Unlock()
		return status, ErrBusy
	}
	m.busy = true
	m.status.State = StateChecking
	m.status.Error = ""
	m.status.Progress = nil
	m.mu.Unlock()

	result, err := m.updater.Apply(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy = false
	m.mergeResult(result)
	if err != nil {
		m.status.State = StateError
		m.status.Error = err.Error()
		return cloneStatus(m.status), err
	}
	now := time.Now().UTC()
	m.status.CheckedAt = &now
	switch {
	case result.Installed && result.RestartRequired:
		m.status.State = StateRestartRequired
	case result.Staged:
		m.status.State = StateStaged
	case result.UpdateAvailable:
		m.status.State = StateAvailable
	default:
		m.status.State = StateUpToDate
	}
	return cloneStatus(m.status), nil
}

// SaveSettings validates, persists and applies mirror/manifest settings. It
// refuses to change the transport while a check/apply is running.
func (m *Manager) SaveSettings(settings Settings) (Status, error) {
	if err := settings.Validate(); err != nil {
		return m.Status(), err
	}
	m.mu.Lock()
	if m.busy {
		status := cloneStatus(m.status)
		m.mu.Unlock()
		return status, ErrBusy
	}
	// Settings are a transport change: serialize them with check/apply so the
	// updater's URL fields are never mutated under a download.
	m.busy = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
	}()

	if err := SaveSettings(m.opts.Home, settings); err != nil {
		return m.Status(), err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.updater.SetSettings(settings); err != nil {
		return cloneStatus(m.status), err
	}
	m.status.MirrorURL = m.updater.EffectiveMirrorURL()
	m.status.ManifestURL = m.updater.EffectiveManifestURL()
	m.status.Channel = string(m.updater.EffectiveChannel())
	m.status.Error = ""
	return cloneStatus(m.status), nil
}

func (m *Manager) reportProgress(progress Progress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State == StateChecking {
		m.status.State = StateDownloading
	}
	if m.status.State == StateDownloading {
		m.status.Progress = &progress
	}
}

func (m *Manager) reportStage(stage Stage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch stage {
	case StageDownloading:
		m.status.State = StateDownloading
	case StageVerifying:
		m.status.State = StateVerifying
	case StageStaging:
		m.status.State = StateStaging
	case StageInstalling:
		m.status.State = StateInstalling
	case StageRestart:
		m.status.State = StateRestartRequired
	}
}

func (m *Manager) mergeResult(result Result) {
	m.status.Current = result.Current
	if result.Latest != "" {
		m.status.Latest = result.Latest
	}
	if result.Channel != "" {
		m.status.Channel = result.Channel
	}
	m.status.Prerelease = result.Prerelease
	m.status.Notes = result.Notes
	m.status.Assets = append([]Asset(nil), result.Assets...)
	m.status.AssetStem = result.AssetStem
	m.status.CanInstall = result.CanInstall
	m.status.UpdateAvailable = result.UpdateAvailable
	if result.Staged {
		m.status.Staged = true
	}
	if result.Installed {
		m.status.Installed = true
	}
	if result.RestartRequired {
		m.status.RestartRequired = true
	}
}

func cloneStatus(status Status) Status {
	status.Assets = append([]Asset(nil), status.Assets...)
	if status.Progress != nil {
		progress := *status.Progress
		status.Progress = &progress
	}
	if status.CheckedAt != nil {
		at := *status.CheckedAt
		status.CheckedAt = &at
	}
	return status
}
