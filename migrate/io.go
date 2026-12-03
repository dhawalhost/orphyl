package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadFile reads, strictly JSON-decodes, and envelope-validates a Migration file.
func LoadFile(path string) (Migration, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Migration{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var m Migration
	if err := dec.Decode(&m); err != nil {
		return Migration{}, fmt.Errorf("load migration %s: %w", path, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Migration{}, fmt.Errorf("unexpected trailing JSON content in %s", path)
	}
	if err := ValidateMigration(m); err != nil {
		return Migration{}, fmt.Errorf("validate migration %s: %w", path, err)
	}
	return m, nil
}

type pendingFile struct {
	path    string
	payload any
}

// WriteResult writes the migrated Definition and retargeted Overlays into outDir
// as new immutable JSON files. It refuses to write anything if res.Compatible is
// false or if any destination file already exists.
func WriteResult(outDir string, res Result) ([]string, error) {
	if strings.TrimSpace(outDir) == "" {
		return nil, newError(CodeMigrationInvalid, res.Migration, "/outDir", "output directory cannot be empty")
	}
	if !res.Compatible {
		return nil, newError(CodeMigrationStepFailed, res.Migration, "/overlays", "refusing to write partial migration output while one or more overlays are incompatible")
	}

	defName, err := safeArtifactFilename(res.Definition.Metadata.ID, res.Definition.Metadata.Version)
	if err != nil {
		return nil, err
	}

	pending := make([]pendingFile, 0, 1+len(res.Overlays))
	defPath := filepath.Join(outDir, "definitions", defName)
	pending = append(pending, pendingFile{path: defPath, payload: res.Definition})

	hasOverlays := false
	for _, ovRes := range res.Overlays {
		if ovRes.MigratedOverlay == nil {
			continue
		}
		hasOverlays = true
		ovName, err := safeArtifactFilename(ovRes.MigratedOverlay.Metadata.ID, ovRes.MigratedOverlay.Metadata.Version)
		if err != nil {
			return nil, err
		}
		ovPath := filepath.Join(outDir, "overlays", ovName)
		pending = append(pending, pendingFile{path: ovPath, payload: *ovRes.MigratedOverlay})
	}

	for _, item := range pending {
		if _, err := os.Stat(item.path); err == nil {
			return nil, newError(
				CodeMigrationVersionConflict,
				res.TargetRef.String(),
				item.path,
				fmt.Sprintf("destination file %s already exists and cannot be overwritten", item.path),
			)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("stat destination %s: %w", item.path, err)
		}
	}

	if err := os.MkdirAll(filepath.Join(outDir, "definitions"), 0o755); err != nil {
		return nil, fmt.Errorf("create definitions directory: %w", err)
	}
	if hasOverlays {
		if err := os.MkdirAll(filepath.Join(outDir, "overlays"), 0o755); err != nil {
			return nil, fmt.Errorf("create overlays directory: %w", err)
		}
	}

	written := make([]string, 0, len(pending))
	for _, item := range pending {
		b, err := json.MarshalIndent(item.payload, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal %s: %w", item.path, err)
		}
		b = append(b, '\n')

		f, err := os.OpenFile(item.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return nil, fmt.Errorf("write %s: %w", item.path, err)
		}
		_, writeErr := f.Write(b)
		closeErr := f.Close()
		if writeErr != nil {
			return nil, fmt.Errorf("write %s: %w", item.path, writeErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close %s: %w", item.path, closeErr)
		}
		written = append(written, item.path)
	}

	sort.Strings(written)
	return written, nil
}

func safeArtifactFilename(id, version string) (string, error) {
	if err := validateIdentifier(id, "id", CodeMigrationInvalid, id, ""); err != nil {
		return "", err
	}
	if err := validateIdentifier(version, "version", CodeMigrationInvalid, version, ""); err != nil {
		return "", err
	}
	if strings.Contains(id, "..") || strings.Contains(version, "..") {
		return "", newError(CodeMigrationInvalid, id+"@"+version, "", "artifact filename component must not contain '..'")
	}
	if strings.ContainsRune(id, filepath.Separator) || strings.ContainsRune(version, filepath.Separator) {
		return "", newError(CodeMigrationInvalid, id+"@"+version, "", "artifact filename component must not contain path separators")
	}
	return fmt.Sprintf("%s_v%s.json", id, version), nil
}
