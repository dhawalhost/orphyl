package pack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/dhawalhost/orphyl/engine"
)

// LoadedPack contains the registered Kinds, immutable Definition snapshots, and parsed Overlays
// loaded from a pack directory on disk.
type LoadedPack struct {
	Registry  *engine.KindRegistry
	Store     *engine.DefinitionStore
	Kinds     []engine.Kind
	Snapshots []engine.Snapshot
	Overlays  []engine.Overlay
}

// LoadDir loads a pack directory containing kinds/, definitions/, and optional overlays/ JSON files.
// Overlays are parsed and envelope-validated but never implicitly applied.
func LoadDir(dir string) (*LoadedPack, error) {
	registry := engine.NewKindRegistry()
	store := engine.NewDefinitionStore(registry)
	lp := &LoadedPack{
		Registry: registry,
		Store:    store,
	}

	kindFiles, err := listJSONFiles(filepath.Join(dir, "kinds"), true)
	if err != nil {
		return nil, err
	}
	for _, f := range kindFiles {
		var k engine.Kind
		if err := decodeStrictFile(f, &k); err != nil {
			return nil, fmt.Errorf("load kind %s: %w", f, err)
		}
		if err := registry.Register(k); err != nil {
			return nil, fmt.Errorf("register kind %s: %w", f, err)
		}
		lp.Kinds = append(lp.Kinds, k)
	}

	defFiles, err := listJSONFiles(filepath.Join(dir, "definitions"), true)
	if err != nil {
		return nil, err
	}
	seenDefs := make(map[string]string, len(defFiles))
	for _, f := range defFiles {
		var d engine.Definition
		if err := decodeStrictFile(f, &d); err != nil {
			return nil, fmt.Errorf("load definition %s: %w", f, err)
		}
		defKey := d.Ref().String()
		if prevFile, dup := seenDefs[defKey]; dup {
			return nil, fmt.Errorf("load definition %s: duplicate definition %s (already loaded from %s)", f, defKey, prevFile)
		}
		seenDefs[defKey] = f
		snap, err := store.Put(d)
		if err != nil {
			return nil, fmt.Errorf("store definition %s: %w", f, err)
		}
		lp.Snapshots = append(lp.Snapshots, snap)
	}

	overlayFiles, err := listJSONFiles(filepath.Join(dir, "overlays"), false)
	if err != nil {
		return nil, err
	}
	for _, f := range overlayFiles {
		ov, err := LoadOverlayFile(f)
		if err != nil {
			return nil, err
		}
		lp.Overlays = append(lp.Overlays, ov)
	}

	return lp, nil
}

// LoadOverlayFile reads and envelope-validates a single Overlay JSON file.
func LoadOverlayFile(path string) (engine.Overlay, error) {
	var ov engine.Overlay
	if err := decodeStrictFile(path, &ov); err != nil {
		return engine.Overlay{}, fmt.Errorf("load overlay %s: %w", path, err)
	}
	if err := engine.ValidateOverlayEnvelope(ov); err != nil {
		return engine.Overlay{}, fmt.Errorf("validate overlay %s: %w", path, err)
	}
	return ov, nil
}

// ValidatePack verifies that every Definition snapshot in lp has valid typed references
// and a cycle-free dependency graph.
func ValidatePack(lp *LoadedPack) error {
	snaps := lp.Store.All()
	for _, snap := range snaps {
		if _, err := engine.BuildGraph(lp.Store, lp.Registry, snap.Definition.Ref()); err != nil {
			return err
		}
	}
	return nil
}

func listJSONFiles(dir string, required bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) && !required {
			return nil, nil
		}
		return nil, fmt.Errorf("read directory %s: %w", dir, err)
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if filepath.Ext(entry.Name()) == ".json" {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

func decodeStrictFile(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON content in %s", path)
	}
	return nil
}
