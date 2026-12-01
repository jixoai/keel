package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// progressWriter forwards bytes to the hash/file writer and reports at most
// ten times a second, so a fast local mirror does not flood the settings API
// with thousands of status updates.
type progressWriter struct {
	dst    io.Writer
	total  int64
	report func(int64)
	wrote  int64
	last   time.Time
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.wrote += int64(n)
	if w.report != nil && (w.last.IsZero() || time.Since(w.last) >= 100*time.Millisecond) {
		w.last = time.Now()
		w.report(w.wrote)
	}
	return n, err
}

func (w *progressWriter) flush(total int64) {
	if w.report != nil {
		w.report(total)
	}
}

// extractUpdateBinary reads the platform asset from a downloaded archive.
func extractUpdateBinary(archivePath, kind, dst, binaryName string) error {
	switch kind {
	case "tar.gz":
		file, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer file.Close()
		gz, err := gzip.NewReader(file)
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return fmt.Errorf("read archive: %w", err)
			}
			if path.Base(hdr.Name) != binaryName || hdr.Typeflag != tar.TypeReg {
				continue
			}
			return writeReader(dst, tr)
		}
		return fmt.Errorf("selfupdate: archive has no %s binary", binaryName)
	case "zip":
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		defer zr.Close()
		for _, file := range zr.File {
			if path.Base(file.Name) != binaryName || file.FileInfo().IsDir() {
				continue
			}
			rc, err := file.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			return writeReader(dst, rc)
		}
		return fmt.Errorf("selfupdate: archive has no %s binary", binaryName)
	default:
		return fmt.Errorf("selfupdate: unknown archive kind %q", kind)
	}
}

func writeReader(dst string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// copyStagedBinary writes the extracted binary next to the target. The write
// is durable before the atomic rename.
func copyStagedBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, 0o755)
}

// verifyStagedBinary catches a wrong-architecture or corrupted extraction
// before the running binary is replaced. The release always reports its tag.
func verifyStagedBinary(ctx context.Context, binary, want string) error {
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(checkCtx, binary, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("selfupdate: downloaded binary did not run: %w: %s", err, strings.TrimSpace(string(out)))
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 || fields[0] != "keel" {
		return fmt.Errorf("selfupdate: downloaded binary printed unexpected version output: %q", strings.TrimSpace(string(out)))
	}
	got := strings.TrimPrefix(fields[1], "v")
	if got != want {
		return fmt.Errorf("selfupdate: downloaded binary reports %s, release is %s", got, want)
	}
	return nil
}

// extractUpdateBinaryBytes is a test seam: the same extractor over an
// in-memory archive, used by unit tests that should not create a temp file
// twice.
func extractUpdateBinaryBytes(archive []byte, kind, dst, binaryName string) error {
	tmp, err := os.CreateTemp("", "keel-update-extract-*.archive")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := io.Copy(tmp, bytes.NewReader(archive)); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return extractUpdateBinary(name, kind, dst, binaryName)
}
