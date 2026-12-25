package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func managerFixture(t *testing.T, archive []byte, asset string) (*httptest.Server, chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(releaseDoc{
				TagName: "v9.9.9",
				Body:    "notes",
				Assets: []releaseAsset{
					{Name: asset, BrowserDownloadURL: srv.URL + "/" + asset, Size: int64(len(archive))},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt"},
				},
			})
		case "/SHA256SUMS.txt":
			sum := sha256.Sum256(archive)
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + asset + "\n"))
		case "/" + asset:
			half := len(archive) / 2
			_, _ = w.Write(archive[:half])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-release
			_, _ = w.Write(archive[half:])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	return srv, release
}

func TestManagerCheckAndApplyStateMachine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	srv, release := managerFixture(t, archive, asset)
	target := filepath.Join(t.TempDir(), "keel")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(Options{
		CurrentVersion: "0.1.0",
		ManifestURL:    srv.URL + "/manifest.json",
		Home:           t.TempDir(),
		Executable:     func() (string, error) { return target, nil },
	})
	if status := manager.Status(); status.State != StateIdle || status.Current != "0.1.0" {
		t.Fatalf("initial status=%+v", status)
	}
	checked, err := manager.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if checked.State != StateAvailable || !checked.CanInstall || checked.Latest != "9.9.9" {
		t.Fatalf("checked=%+v", checked)
	}

	var applied Status
	var applyErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		applied, applyErr = manager.Apply(context.Background())
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := manager.Status()
		if status.State == StateDownloading && status.Progress != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("apply never reached downloading+progress: %+v", manager.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := manager.Check(context.Background()); err != ErrBusy {
		t.Fatalf("concurrent check err=%v want ErrBusy", err)
	}
	close(release)
	<-done
	if applyErr != nil {
		t.Fatal(applyErr)
	}
	if applied.State != StateRestartRequired || !applied.Installed || !applied.RestartRequired {
		t.Fatalf("applied=%+v", applied)
	}
	if applied.Progress == nil || applied.Progress.Percent != 100 {
		t.Fatalf("final progress=%+v", applied.Progress)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) == "old" {
		t.Fatal("target was not replaced")
	}
}

func TestManagerUpToDateAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(releaseDoc{TagName: "v0.1.0"})
	}))
	defer srv.Close()
	manager := NewManager(Options{CurrentVersion: "0.1.0", ManifestURL: srv.URL, Home: t.TempDir()})
	status, err := manager.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateUpToDate || status.UpdateAvailable {
		t.Fatalf("status=%+v", status)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failing.Close()
	bad := NewManager(Options{CurrentVersion: "0.1.0", ManifestURL: failing.URL, Home: t.TempDir()})
	status, err = bad.Check(context.Background())
	if err == nil {
		t.Fatal("expected a check error")
	}
	if status.State != StateError || status.Error == "" {
		t.Fatalf("status=%+v", status)
	}
}

func TestManagerStageTransitions(t *testing.T) {
	manager := NewManager(Options{CurrentVersion: "0.1.0", Home: t.TempDir()})
	for stage, want := range map[Stage]State{
		StageDownloading: StateDownloading,
		StageVerifying:   StateVerifying,
		StageStaging:     StateStaging,
		StageInstalling:  StateInstalling,
		StageRestart:     StateRestartRequired,
	} {
		manager.reportStage(stage)
		if got := manager.Status().State; got != want {
			t.Errorf("stage %q state=%q want %q", stage, got, want)
		}
	}
}

func TestManagerSaveSettings(t *testing.T) {
	home := t.TempDir()
	manager := NewManager(Options{CurrentVersion: "0.1.0", Home: home})
	status, err := manager.SaveSettings(Settings{
		MirrorURL:   "https://gh-proxy.com",
		ManifestURL: "https://example.com/keel/latest.json",
	})
	if err != nil {
		t.Fatal(err)
	}
	if status.MirrorURL != "https://gh-proxy.com" || status.ManifestURL != "https://example.com/keel/latest.json" {
		t.Fatalf("status=%+v", status)
	}
	persisted, err := LoadSettings(home)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.MirrorURL != "https://gh-proxy.com" || persisted.ManifestURL != "https://example.com/keel/latest.json" {
		t.Fatalf("persisted=%+v", persisted)
	}
	if _, err := manager.SaveSettings(Settings{MirrorURL: "http://proxy.example"}); err == nil {
		t.Fatal("accepted a plain HTTP mirror")
	}
}
