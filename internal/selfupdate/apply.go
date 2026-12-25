package selfupdate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// applyUpdate replaces the running executable. Unix allows renaming over a
// running binary; Windows locks it, so a detached helper waits for this
// process to exit and then swaps and starts the new one.
func applyUpdate(staged, exe, goos string) error {
	if goos == "windows" {
		return applyWindowsUpdate(staged, exe)
	}
	if err := os.Rename(staged, exe); err != nil {
		return err
	}
	if err := os.Chmod(exe, 0o755); err != nil {
		return err
	}
	if goos != "darwin" {
		return nil
	}
	app := appBundleFor(exe)
	if app == "" {
		return nil
	}
	if err := signApp(app); err != nil {
		return fmt.Errorf("binary replaced but the app could not be re-signed: %w; reinstall with `keel install --force`", err)
	}
	if _, err := exec.LookPath("codesign"); err == nil {
		if out, err := exec.Command("codesign", "--verify", "--deep", "--strict", app).CombinedOutput(); err != nil {
			return fmt.Errorf("binary replaced but app signature verification failed (%v): %s; reinstall with `keel install --force`", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// signApp ad-hoc signs a generated .app. The release binary is unsigned, so a
// signature is local integrity metadata, not a distribution identity.
func signApp(app string) error {
	if _, err := exec.LookPath("codesign"); err != nil {
		return fmt.Errorf("codesign not found: %w", err)
	}
	out, err := exec.Command("codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SignApp is the exported form used by `keel install`, so the install and
// update paths re-sign the same way.
func SignApp(app string) error { return signApp(app) }

func appBundleFor(exe string) string {
	macOS := filepath.Dir(exe)
	if filepath.Base(macOS) != "MacOS" {
		return ""
	}
	contents := filepath.Dir(macOS)
	if filepath.Base(contents) != "Contents" {
		return ""
	}
	return filepath.Dir(contents)
}

// requestRelaunch starts a detached helper that waits for this process to
// exit and then starts the new version. On Windows, applyWindowsUpdate
// already scheduled the same swap-and-start helper, so this is a no-op.
func requestRelaunch(exe string, pid int, args []string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "freebsd" {
		return fmt.Errorf("relaunch is not implemented on %s", runtime.GOOS)
	}
	command := ""
	if app := appBundleFor(exe); app != "" {
		command = "open -n " + shellQuote(app)
	} else {
		if len(args) == 0 {
			args = []string{"start"}
		}
		parts := make([]string, 0, len(args)+1)
		parts = append(parts, shellQuote(exe))
		for _, arg := range args {
			parts = append(parts, shellQuote(arg))
		}
		command = strings.Join(parts, " ")
	}
	// Bound the wait so a failed graceful shutdown cannot leave a helper
	// running forever; if the old process is still alive, do not start a
	// second copy.
	script := fmt.Sprintf(
		"i=0; while kill -0 %d 2>/dev/null && [ \"$i\" -lt 120 ]; do i=$((i+1)); sleep 1; done; "+
			"if kill -0 %d 2>/dev/null; then exit 0; fi; exec %s",
		pid, pid, command,
	)
	helper := exec.Command("/bin/sh", "-c", script)
	helper.Stdin = nil
	helper.Stdout = nil
	helper.Stderr = nil
	return helper.Start()
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func windowsImageName(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func windowsUpdateScript(staged, exe string, pid int) string {
	image := windowsImageName(exe)
	// Wait for this updater and for every process of the same image name: a
	// running installed app also locks the target. Bound the wait, then retry
	// the move to ride out antivirus briefly; leave a log on final failure.
	return fmt.Sprintf(`@echo off
setlocal
set /a waits=0
:wait_pid
tasklist /FI "PID eq %d" | find "%d" >nul
if not errorlevel 1 (
  ping -n 2 127.0.0.1 >nul
  goto wait_pid
)
:wait_image
tasklist /FI "IMAGENAME eq %s" | find /I "%s" >nul
if not errorlevel 1 goto image_seen
goto replace
:image_seen
set /a waits+=1
if %%waits%% geq 60 goto replace
ping -n 2 127.0.0.1 >nul
goto wait_image
:replace
set /a tries=0
:retry
move /Y "%s" "%s" >nul 2>&1
if not errorlevel 1 goto done
set /a tries+=1
if %%tries%% geq 12 goto failed
ping -n 2 127.0.0.1 >nul
goto retry
:failed
echo keel update: could not replace "%s" > "%s.update.log"
exit /b 1
:done
start "" "%s" start
del "%%~f0"
`, pid, pid, image, image, staged, exe, exe, exe, exe)
}

func applyWindowsUpdate(staged, exe string) error {
	helper := exe + ".update.cmd"
	script := windowsUpdateScript(staged, exe, os.Getpid())
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		return err
	}
	return exec.Command("cmd", "/c", "start", "", "cmd", "/c", helper).Start()
}
