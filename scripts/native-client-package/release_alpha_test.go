package main

// Static checks for the alpha release lane in .github/workflows/release.yml
// (issue #763): the plan job classifies the tag, the go-build matrix reads the
// plan's targets, the native macOS x86_64 step is skipped for alpha, the
// version gate distinguishes stable and alpha rules, and the publish step
// marks alpha prereleases and skips the notes file requirement.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReleaseWorkflowAlphaLane(t *testing.T) {
	body, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(body)

	plan := stripComments(jobBlock(t, workflow, "plan"))
	for _, want := range []string{
		"scripts/release-plan.sh --tag",
		"steps.plan.outputs.targets",
		"steps.plan.outputs.alpha",
		"steps.plan.outputs.base",
		"steps.plan.outputs.version",
	} {
		if !strings.Contains(plan, want) {
			t.Errorf("plan job lost %q:\n%s", want, plan)
		}
	}

	// The go-build matrix is the plan's targets, never a hard-coded five-row
	// list that would build every platform for an alpha tag.
	goBuild := stripComments(jobBlock(t, workflow, "go-build"))
	if !strings.Contains(goBuild, "target: ${{ fromJSON(needs.plan.outputs.targets) }}") {
		t.Errorf("go-build matrix is not driven by the plan:\n%s", goBuild)
	}
	if strings.Contains(goBuild, "goarch: arm64 }") && strings.Contains(goBuild, "- { goos: linux") {
		t.Errorf("go-build still hard-codes the five-target list:\n%s", goBuild)
	}
	if !strings.Contains(goBuild, "needs.plan.result == 'success'") {
		t.Errorf("go-build does not fail closed on the plan job")
	}

	// native-macos: the x86_64 packaging step and its upload are conditional on
	// alpha, so an alpha run packages arm64 only.
	macos := stripComments(jobBlock(t, workflow, "native-macos"))
	x86Index := strings.Index(macos, "package the native client (x86_64)")
	if x86Index < 0 {
		t.Fatal("native-macos lost the x86_64 step; the jobBlock parser is wrong")
	}
	x86Step := macos[x86Index:]
	if next := strings.Index(x86Step, "\n      - "); next >= 0 {
		x86Step = x86Step[:next]
	}
	if !strings.Contains(x86Step, "if: ${{ needs.plan.outputs.alpha != 'true' }}") {
		t.Errorf("the x86_64 native client step is not gated on alpha:\n%s", x86Step)
	}
	// The x86_64 artifact upload carries the same alpha gate.
	if !strings.Contains(macos, "name: keel-native-client-x86_64") {
		t.Error("native-macos lost the x86_64 artifact upload")
	} else if uploadIndex := strings.Index(macos, "name: keel-native-client-x86_64"); uploadIndex >= 0 {
		before := macos[:uploadIndex]
		if last := strings.LastIndex(before, "\n      - "); last >= 0 {
			before = before[last:]
		}
		if !strings.Contains(before, "if: ${{ needs.plan.outputs.alpha != 'true' }}") {
			t.Errorf("the x86_64 artifact upload is not gated on alpha:\n%s", before)
		}
	}
	// arm64 carries the base version, not the full alpha tag.
	if !strings.Contains(macos, `VERSION="${{ needs.plan.outputs.base }}"`) {
		t.Errorf("the native client version check is not the base version:\n%s", macos)
	}

	// version-gate: stable checks HEAD == tag commit; alpha checks the tag is
	// on main, the source constant is the base, and a build stamped with the
	// full alpha version reports that full version.
	gate := stripComments(jobBlock(t, workflow, "version-gate"))
	for _, want := range []string{
		`ALPHA="${{ needs.plan.outputs.alpha }}"`,
		`BASE="${{ needs.plan.outputs.base }}"`,
		`identical|behind`,
		`SOURCE" != "$BASE"`,
		`go run -ldflags "-X main.version=$VERSION"`,
		`BUILT" != "$VERSION"`,
		`does not point at the checked-out source`,
	} {
		if !strings.Contains(gate, want) {
			t.Errorf("version-gate lost %q:\n%s", want, gate)
		}
	}

	// The Go build stamps the full release version (identity for keel version
	// and the updater), never the base.
	if strings.Contains(goBuild, "BINARY_VERSION") {
		t.Errorf("go-build still overrides the binary version with the base:\n%s", goBuild)
	}
	if !strings.Contains(goBuild, `-X main.version=$VERSION`) {
		t.Errorf("go-build does not stamp the full release version:\n%s", goBuild)
	}
	// The web payload is stamped with the full release version too, and the
	// reuse check verifies against it.
	if !strings.Contains(stripComments(jobBlock(t, workflow, "web-client")), "KEEL_WEB_RELEASE_VERSION: ${{ needs.plan.outputs.version }}") {
		t.Error("web-client does not stamp the full release version")
	}
	if !strings.Contains(goBuild, `--expected "${{ needs.version-gate.outputs.version }}"`) {
		t.Error("the reused web payload check does not verify the full release version")
	}

	// release: prerelease title/flag for alpha, notes file only for stable, and
	// no standalone web zip for alpha.
	release := stripComments(jobBlock(t, workflow, "release"))
	for _, want := range []string{
		`--prerelease --verify-tag`,
		`keel $VERSION (alpha)`,
		`scripts/release-alpha-notes.sh`,
		`--title "keel $VERSION" --notes-file "$NOTES_FILE"`,
		`docs/releases/$TAG.md`,
		`needs.plan.outputs.alpha`,
	} {
		if !strings.Contains(release, want) {
			t.Errorf("release job lost %q:\n%s", want, release)
		}
	}
}

// TestReleasePlanScriptAlphaMode exercises the real script the workflow calls:
// an alpha tag yields the two-target matrix and base/version pair.
func TestReleasePlanScriptAlphaMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash fixture")
	}
	script, err := filepath.Abs("../../scripts/release-plan.sh")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("bash", script, "--tag", "v0.40.0-alpha.3").CombinedOutput()
	if err != nil {
		t.Fatalf("release-plan failed: %v\n%s", err, out)
	}
	lines := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			lines[key] = value
		}
	}
	if lines["alpha"] != "true" || lines["base"] != "0.40.0" || lines["version"] != "0.40.0-alpha.3" {
		t.Fatalf("plan=%v", lines)
	}
	if lines["targets"] != `[{"goos":"darwin","goarch":"arm64"},{"goos":"windows","goarch":"amd64"}]` {
		t.Fatalf("alpha targets=%q", lines["targets"])
	}
	// A stable tag yields the full matrix and base == version.
	out, err = exec.Command("bash", script, "--tag", "v0.40.0").CombinedOutput()
	if err != nil {
		t.Fatalf("release-plan stable failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "alpha=false") || !strings.Contains(string(out), `"goos":"linux"`) {
		t.Fatalf("stable plan=%s", out)
	}
	// An invalid tag fails closed.
	if out, err := exec.Command("bash", script, "--tag", "v0.40.0-rc.1").CombinedOutput(); err == nil {
		t.Fatalf("invalid tag accepted: %s", out)
	}
}
