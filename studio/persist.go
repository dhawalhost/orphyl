package studio

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
)

func loadMigrationsDir(packDir string) ([]migrate.Migration, error) {
	migDir := filepath.Join(packDir, "migrations")
	entries, err := os.ReadDir(migDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read migrations directory %s: %w", migDir, err)
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		files = append(files, filepath.Join(migDir, entry.Name()))
	}
	sort.Strings(files)

	migrations := make([]migrate.Migration, 0, len(files))
	for _, f := range files {
		m, err := migrate.LoadFile(f)
		if err != nil {
			return nil, err
		}
		migrations = append(migrations, m)
	}
	return migrations, nil
}

func writeImmutableJSON(baseDir, subdir, id, version string, payload any) (string, error) {
	if strings.TrimSpace(baseDir) == "" {
		return "", &engine.Error{
			Code:    "STUDIO_WRITE_ERROR",
			Message: "cannot persist to disk: pack directory is not configured",
		}
	}
	if err := validateFilenamePart(id, "id"); err != nil {
		return "", err
	}
	if err := validateFilenamePart(version, "version"); err != nil {
		return "", err
	}

	targetDir := filepath.Join(baseDir, subdir)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create directory %s: %w", targetDir, err)
	}

	filename := fmt.Sprintf("%s_v%s.json", id, version)
	fullPath := filepath.Join(targetDir, filename)

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal %s: %w", fullPath, err)
	}
	data = append(data, '\n')

	f, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return "", &engine.Error{
				Code:     migrate.CodeMigrationVersionConflict,
				Artifact: id + "@" + version,
				Path:     fullPath,
				Message:  fmt.Sprintf("destination file %s already exists and cannot be overwritten", fullPath),
			}
		}
		return "", fmt.Errorf("create file %s: %w", fullPath, err)
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return "", fmt.Errorf("write file %s: %w", fullPath, writeErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close file %s: %w", fullPath, closeErr)
	}
	return fullPath, nil
}

func writeUpsertJSON(baseDir, subdir, kindID, id string, payload any) (string, error) {
	if strings.TrimSpace(baseDir) == "" {
		return "", &engine.Error{
			Code:    "STUDIO_WRITE_ERROR",
			Message: "cannot persist to disk: pack directory is not configured",
		}
	}
	if err := validateFilenamePart(kindID, "kind"); err != nil {
		return "", err
	}
	if err := validateFilenamePart(id, "id"); err != nil {
		return "", err
	}

	targetDir := filepath.Join(baseDir, subdir)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create directory %s: %w", targetDir, err)
	}

	filename := fmt.Sprintf("%s_%s.json", kindID, id)
	fullPath := filepath.Join(targetDir, filename)

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal %s: %w", fullPath, err)
	}
	data = append(data, '\n')

	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", fmt.Errorf("write file %s: %w", fullPath, err)
	}
	return fullPath, nil
}

func validateFilenamePart(val, label string) error {
	if strings.TrimSpace(val) == "" {
		return &engine.Error{Code: engine.CodeDefInvalid, Message: fmt.Sprintf("%s cannot be empty", label)}
	}
	if strings.ContainsAny(val, " \t\r\n/@\\") || strings.Contains(val, "..") {
		return &engine.Error{Code: engine.CodeDefInvalid, Artifact: val, Message: fmt.Sprintf("%s %q contains invalid path characters", label, val)}
	}
	return nil
}
