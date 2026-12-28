package modelcatalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jixoai/keel/internal/modelcfg"
)

// Persistence layout under $KEEL_HOME/model-catalog/ (never the DB):
//
//	models.csv                 exact downloaded CSV bytes
//	models.csv.columns.json    exact downloaded column contract bytes
//	meta.json                  commit record: release/commit + digests + counts
//
// Every file is written to a same-directory temp file and renamed; meta.json
// is renamed last. A crash mid-rename therefore leaves a state the loader
// rejects (digest/count mismatch) and boot falls back to the embedded catalog
// rather than serving a mix.
const (
	persistedCSVName     = "models.csv"
	persistedColumnsName = "models.csv.columns.json"
	persistedMetaName    = "meta.json"
	persistedMetaSchema  = 1
)

type persistedMeta struct {
	SchemaVersion int    `json:"schemaVersion"`
	Source        string `json:"source"`
	Release       string `json:"release"`
	Commit        string `json:"commit,omitempty"`
	SHA256        string `json:"sha256"`
	Bytes         int    `json:"bytes"`
	ColumnsSHA256 string `json:"columnsSha256"`
	ColumnsBytes  int    `json:"columnsBytes"`
	Rows          int    `json:"rows"`
	Columns       int    `json:"columns"`
	Providers     int    `json:"providers"`
	FetchedAt     string `json:"fetchedAt"`
}

func persistCopy(dir string, csvBytes, columnsBytes []byte, meta persistedMeta) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create cache directory: %w", err)
	}
	metaRaw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	metaRaw = append(metaRaw, '\n')
	files := []struct {
		name string
		data []byte
	}{
		{persistedCSVName, csvBytes},
		{persistedColumnsName, columnsBytes},
		// meta.json is the commit record and is renamed last.
		{persistedMetaName, metaRaw},
	}
	// Stage every temp file first so a write failure never leaves a renamed
	// subset of the new copy.
	temps := make([]string, len(files))
	for i, file := range files {
		temp, err := os.CreateTemp(dir, ".model-catalog-"+file.name+"-*")
		if err != nil {
			cleanupTemps(temps[:i])
			return err
		}
		temps[i] = temp.Name()
		if _, err := io.Copy(temp, bytes.NewReader(file.data)); err != nil {
			_ = temp.Close()
			cleanupTemps(temps[:i+1])
			return err
		}
		if err := temp.Sync(); err != nil {
			_ = temp.Close()
			cleanupTemps(temps[:i+1])
			return err
		}
		if err := temp.Chmod(0o600); err != nil {
			_ = temp.Close()
			cleanupTemps(temps[:i+1])
			return err
		}
		if err := temp.Close(); err != nil {
			cleanupTemps(temps[:i+1])
			return err
		}
	}
	for i, file := range files {
		if err := os.Rename(temps[i], filepath.Join(dir, file.name)); err != nil {
			cleanupTemps(temps[i:])
			return err
		}
	}
	return nil
}

func cleanupTemps(paths []string) {
	for _, path := range paths {
		if path != "" {
			_ = os.Remove(path)
		}
	}
}

func loadPersisted(dir string) (bool, persistedMeta, *modelcfg.CSVCatalog, error) {
	var meta persistedMeta
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, meta, nil, nil
		}
		return false, meta, nil, err
	}
	if !info.IsDir() {
		return false, meta, nil, fmt.Errorf("cache path %q is not a directory", dir)
	}
	metaPath := filepath.Join(dir, persistedMetaName)
	metaRaw, err := readFileLimited(metaPath, 64<<10)
	if err != nil {
		if os.IsNotExist(err) {
			// No commit record: an empty directory means no persisted copy; data
			// files without meta are a partial copy and must be reported.
			_, csvErr := os.Stat(filepath.Join(dir, persistedCSVName))
			_, colErr := os.Stat(filepath.Join(dir, persistedColumnsName))
			if os.IsNotExist(csvErr) && os.IsNotExist(colErr) {
				return false, meta, nil, nil
			}
			return false, meta, nil, errors.New("persisted model catalog is incomplete: meta.json is missing")
		}
		return false, meta, nil, fmt.Errorf("read %s: %w", persistedMetaName, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(metaRaw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&meta); err != nil {
		return false, meta, nil, fmt.Errorf("%s: %w", persistedMetaName, err)
	}
	if decoder.More() {
		return false, meta, nil, fmt.Errorf("%s carries trailing JSON", persistedMetaName)
	}
	if err := validatePersistedMeta(meta); err != nil {
		return false, meta, nil, err
	}
	csvBytes, err := readFileLimited(filepath.Join(dir, persistedCSVName), maxCSVBytes)
	if err != nil {
		return false, meta, nil, fmt.Errorf("read persisted %s: %w", persistedCSVName, err)
	}
	columnsBytes, err := readFileLimited(filepath.Join(dir, persistedColumnsName), maxColumnsBytes)
	if err != nil {
		return false, meta, nil, fmt.Errorf("read persisted %s: %w", persistedColumnsName, err)
	}
	if len(csvBytes) != meta.Bytes || sha256Hex(csvBytes) != meta.SHA256 {
		return false, meta, nil, errors.New("persisted models.csv does not match meta.json digest/bytes")
	}
	if len(columnsBytes) != meta.ColumnsBytes || sha256Hex(columnsBytes) != meta.ColumnsSHA256 {
		return false, meta, nil, errors.New("persisted models.csv.columns.json does not match meta.json digest/bytes")
	}
	catalog, err := modelcfg.LoadRefreshedCSVCatalog(csvBytes, columnsBytes, modelcfg.EmbeddedIconManifestJSON(), meta.Release, meta.Commit)
	if err != nil {
		return false, meta, nil, fmt.Errorf("persisted catalog is invalid: %w", err)
	}
	rows, providers := catalog.Counts()
	if rows != meta.Rows || catalog.ColumnCount() != meta.Columns || providers != meta.Providers {
		return false, meta, nil, fmt.Errorf("persisted catalog counts %d/%d/%d do not match meta.json %d/%d/%d",
			rows, catalog.ColumnCount(), providers, meta.Rows, meta.Columns, meta.Providers)
	}
	return true, meta, catalog, nil
}

func validatePersistedMeta(meta persistedMeta) error {
	if meta.SchemaVersion != persistedMetaSchema {
		return fmt.Errorf("persisted meta schemaVersion %d is not supported", meta.SchemaVersion)
	}
	if meta.Source != "refreshed" {
		return fmt.Errorf("persisted meta source %q is not refreshed", meta.Source)
	}
	if !releaseTagPattern.MatchString(meta.Release) {
		return fmt.Errorf("persisted meta release %q is invalid", meta.Release)
	}
	if meta.Commit != "" && !commitPattern.MatchString(meta.Commit) {
		return fmt.Errorf("persisted meta commit %q is invalid", meta.Commit)
	}
	if !sha256Pattern.MatchString(meta.SHA256) || meta.Bytes <= 0 || meta.Bytes > maxCSVBytes {
		return errors.New("persisted meta CSV digest/bytes are invalid")
	}
	if !sha256Pattern.MatchString(meta.ColumnsSHA256) || meta.ColumnsBytes <= 0 || meta.ColumnsBytes > maxColumnsBytes {
		return errors.New("persisted meta columns digest/bytes are invalid")
	}
	if meta.Rows <= 0 || meta.Columns != 41 || meta.Providers <= 0 {
		return errors.New("persisted meta catalog counts are invalid")
	}
	if _, err := time.Parse(time.RFC3339, meta.FetchedAt); err != nil {
		return fmt.Errorf("persisted meta fetchedAt %q is not RFC3339", meta.FetchedAt)
	}
	return nil
}

func readFileLimited(path string, max int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", path)
	}
	if info.Size() > max {
		return nil, fmt.Errorf("file size %d exceeds limit %d", info.Size(), max)
	}
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("file exceeds limit %d", max)
	}
	return data, nil
}
