//go:build sqlite

package main

// The integration half of the identity-anchor fix: `keel start`'s local mount and
// the loaded deployment document must open the same database under ONE anchor. A
// second anchor is not cosmetic: each one adopts the database independently, so
// two files would record one deployment and a later reset/move would see half of
// it.
//
// It carries the sqlite tag because it opens a real core store (several times).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storagemount"
)

// TestDeploymentDocumentAnchorIsSharedByTwoOpens is the integration assertion:
// the local deployment document is loaded twice (the way `keel start` and then
// `keel storage mounts --config` do) and both opens use the same anchor. A
// second open of an existing deployment must reconcile, not adopt into a fresh
// anchor, and no .keel anchor may appear.
func TestDeploymentDocumentAnchorIsSharedByTwoOpens(t *testing.T) {
	home := localHomeForTest(t)
	tenant := anchorTestTenant
	if _, _, err := ensureLocalConfigFile(tenant, "127.0.0.1:13750"); err != nil {
		t.Fatalf("ensureLocalConfigFile: %v", err)
	}
	// The deploy document reuses KEEL_HOME/data/keel.db, which `keel start`
	// creates; making the directory keeps this test on the anchor question.
	if err := os.MkdirAll(filepath.Join(home, "data"), 0o700); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}

	openLoadedDocument := func(label string) *storagemount.Manager {
		t.Helper()
		project, err := deploymentconfig.LoadProject(home,
			deploymentconfig.WithGlobalPath(localConfigPath()),
			deploymentconfig.WithEnv(os.LookupEnv),
		)
		if err != nil {
			t.Fatalf("%s LoadProject: %v", label, err)
		}
		anchor := storageIdentityFile(project)
		if anchor != localConfigAnchorPath() {
			t.Fatalf("%s anchor = %q, want %q", label, anchor, localConfigAnchorPath())
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		manager, err := storagemount.Open(ctx, storagemount.Config{
			CoreMount:    project.Config.Storage.CoreMount,
			Mounts:       project.Config.Storage.Mounts,
			DSNs:         project.Secrets.MountDSNs,
			IdentityFile: anchor,
		}, storagemount.Deps{TenantID: tenant})
		if err != nil {
			t.Fatalf("%s storagemount.Open: %v", label, err)
		}
		return manager
	}

	// First open is exactly `keel start`: the local mount's own anchor.
	localMount, err := localSQLiteMount()
	if err != nil {
		t.Fatalf("localSQLiteMount: %v", err)
	}
	if localMount.anchor != localConfigAnchorPath() {
		t.Fatalf("keel start anchor = %q, want %q", localMount.anchor, localConfigAnchorPath())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first, err := storagemount.Open(ctx, localMount.storageConfig(), storagemount.Deps{TenantID: tenant})
	if err != nil {
		t.Fatalf("keel start storagemount.Open: %v", err)
	}
	firstAnchor := localConfigAnchorPath()
	if _, err := os.Stat(firstAnchor); err != nil {
		t.Fatalf("first open did not write the root anchor: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first manager: %v", err)
	}

	// Second open is `keel storage mounts --config $KEEL_HOME/config.toml` (or
	// serve/admin reading the same file): the loaded document, same anchor.
	second := openLoadedDocument("storage mounts --config")
	if err := second.Close(); err != nil {
		t.Fatalf("close second manager: %v", err)
	}
	// The lint on the helper: it must be exercised with a *second* document load
	// after the first open wrote the anchor.
	third := openLoadedDocument("serve --config")
	if err := third.Close(); err != nil {
		t.Fatalf("close third manager: %v", err)
	}

	// Exactly one anchor exists; the local install's.
	duplicate := filepath.Join(home, ".keel", storagemount.AnchorFileName)
	if _, err := os.Stat(duplicate); err == nil {
		t.Fatalf("a second anchor was created at %q", duplicate)
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat %s: %v", duplicate, err)
	}
	raw, err := os.ReadFile(firstAnchor)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	var anchor storagemount.Anchor
	if err := json.Unmarshal(raw, &anchor); err != nil {
		t.Fatalf("parse anchor: %v", err)
	}
	if anchor.DeploymentID == "" || anchor.CoreMount != localMountName {
		t.Fatalf("anchor = %+v, want a deployment id and core mount %q", anchor, localMountName)
	}
}
