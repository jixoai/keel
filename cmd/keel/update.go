// `keel update`: unsigned self-update from the project's GitHub releases.
//
// The updater itself lives in internal/selfupdate so the Settings → About UI
// and this command share one download/checksum/stage/replace path. This file
// owns only the CLI flags and their text output.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/jixoai/keel/internal/selfupdate"
)

// updateAssetStem is the single product asset stem. There are no keel-full or
// keel-lite variants any more; an old variant installation is told to reinstall
// (see internal/selfupdate.ErrLegacyVariant).
var updateAssetStem = assetStem

// updatePlatform resolves the GOOS/GOARCH the updater selects release assets
// for. It is a seam so tests can exercise the alpha lane (darwin/arm64 +
// windows/amd64 only) or the unsupported-platform refusal on any host.
var updatePlatform = func() (string, string) { return runtime.GOOS, runtime.GOARCH }

func runUpdateCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		check    = fs.Bool("check", false, "only report whether a newer release exists")
		force    = fs.Bool("force", false, "reinstall the latest release even when the version matches")
		manifest = fs.String("manifest", "", "release page, GitHub API JSON or custom manifest (default: persisted setting, KEEL_UPDATE_MANIFEST, then the project release page)")
		mirror   = fs.String("mirror", "", "gh-proxy prefix or {url} template used for the manifest and every asset (default: persisted setting, then KEEL_UPDATE_MIRROR / KEEL_DOWNLOAD_MIRROR / KEEL_GH_PROXY)")
		channel  = fs.String("channel", "", "update channel: stable (default) or alpha (default: persisted setting, KEEL_UPDATE_CHANNEL, then stable)")
		jsonOut  = fs.Bool("json", false, "print the check result as JSON (use with --check)")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := selfupdate.ValidateChannel(*channel); err != nil {
		fmt.Fprintf(stderr, "keel update: %v\n", err)
		return 2
	}
	goos, goarch := updatePlatform()
	updater := selfupdate.New(selfupdate.Options{
		CurrentVersion: version,
		ManifestURL:    *manifest,
		MirrorURL:      *mirror,
		Channel:        *channel,
		Force:          *force,
		Home:           keelHome(),
		AssetStem:      updateAssetStem,
		GOOS:           goos,
		GOARCH:         goarch,
	})
	ctx := context.Background()
	result, err := updater.Check(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "keel update: %v\n", err)
		return 1
	}
	effectiveChannel := selfupdate.EffectiveChannelLabel(updater, result)
	if *check && *jsonOut {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			fmt.Fprintf(stderr, "keel update: %v\n", err)
			return 1
		}
		return 0
	}
	if result.Comparison < 0 {
		fmt.Fprintf(stdout, "keel %s is newer than the latest %s release %s; nothing to do\n", version, effectiveChannel, result.Latest)
		return 0
	}
	if !result.UpdateAvailable {
		if result.Prerelease && effectiveChannel == string(selfupdate.ChannelStable) {
			fmt.Fprintf(stdout, "keel %s is up to date (%s channel; latest %s is a prerelease and is skipped)\n", version, effectiveChannel, result.Latest)
			return 0
		}
		fmt.Fprintf(stdout, "keel %s is up to date (%s channel, latest %s)\n", version, effectiveChannel, result.Latest)
		return 0
	}
	if !result.CanInstall {
		fmt.Fprintf(stderr, "keel update: release %s has no installable asset for %s/%s\n", result.Latest, goos, goarch)
		return 1
	}
	if *check {
		kind := ""
		if result.Prerelease {
			kind = " prerelease"
		}
		fmt.Fprintf(stdout, "keel %s → %s available (%s channel%s; %s)\n", version, result.Latest, effectiveChannel, kind, result.AssetName)
		return 0
	}

	if result.Prerelease {
		fmt.Fprintf(stdout, "downloading %s (%s, alpha prerelease)\n", result.AssetName, result.Latest)
	} else {
		fmt.Fprintf(stdout, "downloading %s (%s)\n", result.AssetName, result.Latest)
	}
	applied, err := updater.Apply(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "keel update: %v\n", err)
		return 1
	}
	if !applied.Installed {
		fmt.Fprintf(stdout, "keel %s is up to date (%s channel, latest %s)\n", version, effectiveChannel, applied.Latest)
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
