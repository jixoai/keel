// `keel update`: unsigned self-update from the project's GitHub releases.
//
// The updater itself lives in internal/selfupdate so the Settings → About UI
// and this command share one download/checksum/stage/replace path. This file
// owns only the CLI flags and their text output.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/jixoai/keel/internal/selfupdate"
)

// updateAssetStem is the release variant stem for this build ("keel",
// "keel-full" or "keel-lite"). The release-slim runtime variant files define
// it at build time; the source build is "keel". Keeping the hook here lets the
// updater stay in internal/selfupdate while a variant build names itself.
var updateAssetStem = currentRuntimeVariant().assetStem()

func runUpdateCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		check    = fs.Bool("check", false, "only report whether a newer release exists")
		force    = fs.Bool("force", false, "reinstall the latest release even when the version matches")
		manifest = fs.String("manifest", "", "release page, GitHub API JSON or custom manifest (default: persisted setting, KEEL_UPDATE_MANIFEST, then the project release page)")
		mirror   = fs.String("mirror", "", "gh-proxy prefix or {url} template used for the manifest and every asset (default: persisted setting, then KEEL_UPDATE_MIRROR / KEEL_DOWNLOAD_MIRROR / KEEL_GH_PROXY)")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	updater := selfupdate.New(selfupdate.Options{
		CurrentVersion: version,
		ManifestURL:    *manifest,
		MirrorURL:      *mirror,
		Force:          *force,
		Home:           keelHome(),
		AssetStem:      updateAssetStem,
	})
	ctx := context.Background()
	result, err := updater.Check(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "keel update: %v\n", err)
		return 1
	}
	if result.Comparison < 0 {
		fmt.Fprintf(stdout, "keel %s is newer than the latest release %s; nothing to do\n", version, result.Latest)
		return 0
	}
	if !result.UpdateAvailable {
		fmt.Fprintf(stdout, "keel %s is up to date (latest %s)\n", version, result.Latest)
		return 0
	}
	if !result.CanInstall {
		fmt.Fprintf(stderr, "keel update: release %s has no installable asset for %s/%s\n", result.Latest, runtime.GOOS, runtime.GOARCH)
		return 1
	}
	if *check {
		fmt.Fprintf(stdout, "keel %s → %s available (%s)\n", version, result.Latest, result.AssetName)
		return 0
	}

	fmt.Fprintf(stdout, "downloading %s (%s)\n", result.AssetName, result.Latest)
	applied, err := updater.Apply(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "keel update: %v\n", err)
		return 1
	}
	if !applied.Installed {
		fmt.Fprintf(stdout, "keel %s is up to date (latest %s)\n", version, applied.Latest)
		return 0
	}
	if runtime.GOOS == "windows" {
		exe, _ := os.Executable()
		fmt.Fprintf(stdout, "update staged; close Keel if it is running — it will be replaced and restarted (failure log: %s.update.log)\n", exe)
	} else {
		fmt.Fprintf(stdout, "updated to %s; restart keel to use it\n", applied.Latest)
	}
	return 0
}
