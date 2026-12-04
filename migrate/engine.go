package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
)

// OverlaysForTarget filters overlays matching target deterministically sorted by
// canonical overlay identifier ("Overlay/<id>@<version>").
func OverlaysForTarget(overlays []engine.Overlay, target engine.Reference) []engine.Overlay {
	var matched []engine.Overlay
	for _, ov := range overlays {
		if ov.Spec.Target == target {
			matched = append(matched, ov)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		return overlayArtifact(matched[i]) < overlayArtifact(matched[j])
	})
	return matched
}

// Run executes a declarative Migration purely and deterministically against an
// existing Definition snapshot, validates the resulting Definition against the
// target Kind version (schema + references + P2 constraints), retargets and
// dry-run validates any explicit Overlays, and scans downstream dependents.
//
// Run never mutates store or registry.
func Run(store *engine.DefinitionStore, registry *engine.KindRegistry, migration Migration, opts Options) (Result, error) {
	artifact := migration.Artifact()
	if store == nil || registry == nil {
		return Result{}, newError(CodeMigrationInvalid, artifact, "", "migration requires non-nil store and registry")
	}
	if err := ValidateMigration(migration); err != nil {
		return Result{}, err
	}
	if err := opts.Target.Validate(opts.Target.String(), "/target"); err != nil {
		return Result{}, err
	}
	if err := validateIdentifier(opts.NewVersion, "newVersion", CodeMigrationInvalid, artifact, "/newVersion"); err != nil {
		return Result{}, err
	}
	if opts.NewVersion == "latest" {
		return Result{}, newError(CodeMigrationInvalid, artifact, "/newVersion", "newVersion \"latest\" is not allowed")
	}

	newOverlayVer := opts.NewOverlayVersion
	if newOverlayVer == "" {
		newOverlayVer = opts.NewVersion
	} else {
		if err := validateIdentifier(newOverlayVer, "newOverlayVersion", CodeMigrationInvalid, artifact, "/newOverlayVersion"); err != nil {
			return Result{}, err
		}
		if newOverlayVer == "latest" {
			return Result{}, newError(CodeMigrationInvalid, artifact, "/newOverlayVersion", "newOverlayVersion \"latest\" is not allowed")
		}
	}

	if _, _, err := registry.Get(migration.Spec.TargetKind, migration.Spec.FromKindVersion); err != nil {
		return Result{}, err
	}
	toKind, toCompiled, err := registry.Get(migration.Spec.TargetKind, migration.Spec.ToKindVersion)
	if err != nil {
		return Result{}, err
	}

	oldSnap, err := store.Get(opts.Target)
	if err != nil {
		return Result{}, err
	}
	if oldSnap.Definition.Kind != migration.Spec.TargetKind {
		return Result{}, newError(
			CodeMigrationTargetMismatch,
			artifact,
			"/spec/targetKind",
			fmt.Sprintf("migration targets Kind %q, got Definition kind %q", migration.Spec.TargetKind, oldSnap.Definition.Kind),
		)
	}
	if oldSnap.KindVersion != migration.Spec.FromKindVersion {
		return Result{}, newError(
			CodeMigrationTargetMismatch,
			artifact,
			"/spec/fromKindVersion",
			fmt.Sprintf("migration expects source kindVersion %q, got %q", migration.Spec.FromKindVersion, oldSnap.KindVersion),
		)
	}

	newRef := engine.Reference{
		Kind:    oldSnap.Definition.Kind,
		ID:      oldSnap.Definition.Metadata.ID,
		Version: opts.NewVersion,
	}
	if opts.NewVersion == oldSnap.Definition.Metadata.Version {
		return Result{}, newError(
			CodeMigrationVersionConflict,
			newRef.String(),
			"/metadata/version",
			fmt.Sprintf("new definition version %q must differ from source version %q", opts.NewVersion, oldSnap.Definition.Metadata.Version),
		)
	}
	if _, err := store.Get(newRef); err == nil {
		return Result{}, newError(
			CodeMigrationVersionConflict,
			newRef.String(),
			"/metadata/version",
			fmt.Sprintf("target snapshot %s already exists and is immutable", newRef.String()),
		)
	}

	specObj, err := engine.DecodeJSONObject(oldSnap.Definition.Spec)
	if err != nil {
		return Result{}, wrapError(engine.CodeDefInvalid, oldSnap.Definition.Ref().String(), "/spec", "failed to decode source definition spec", err)
	}
	if err := applyStepsToDefinition(artifact, specObj, migration.Spec.Steps); err != nil {
		return Result{}, err
	}
	canonBytes, err := engine.CanonicalMarshal(specObj)
	if err != nil {
		return Result{}, wrapError(CodeMigrationStepFailed, artifact, "/spec", "failed to canonicalize migrated spec", err)
	}
	canonSpec := json.RawMessage(canonBytes)

	newDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       oldSnap.Definition.Kind,
		Metadata: engine.Metadata{
			ID:          oldSnap.Definition.Metadata.ID,
			Version:     opts.NewVersion,
			KindVersion: migration.Spec.ToKindVersion,
		},
		Spec: canonSpec,
	}

	if err := toCompiled.Validate(newRef.String(), canonSpec); err != nil {
		return Result{}, err
	}
	if err := engine.ValidateLocalConstraints(toKind, newRef.String(), canonSpec); err != nil {
		return Result{}, err
	}
	if err := registry.ValidateSpec(oldSnap.Definition.Kind, toKind.Metadata.Version, newRef.String(), canonSpec); err != nil {
		return Result{}, err
	}

	candidateSnap := engine.Snapshot{
		Definition:  newDef,
		KindVersion: toKind.Metadata.Version,
	}
	refs, err := engine.ValidateReferences(store, registry, candidateSnap)
	if err != nil {
		return Result{}, err
	}

	baseEffectiveSpecs := make(map[string][]byte, len(refs)+1)
	baseEffectiveSpecs[newRef.String()] = canonSpec
	for _, ref := range refs {
		depSnap, err := store.Get(ref)
		if err != nil {
			return Result{}, err
		}
		baseEffectiveSpecs[ref.String()] = depSnap.Definition.Spec
	}
	if err := engine.ValidateGraphConstraints(toKind, newRef.String(), canonSpec, baseEffectiveSpecs); err != nil {
		return Result{}, err
	}

	contentHash, err := engine.CanonicalHash(newDef)
	if err != nil {
		return Result{}, wrapError(engine.CodeDefInvalid, newRef.String(), "", "failed to compute migrated definition hash", err)
	}

	fieldChanges, err := engine.DiffDefinitions(oldSnap.Definition, newDef)
	if err != nil {
		return Result{}, err
	}
	if fieldChanges == nil {
		fieldChanges = make([]engine.FieldDiff, 0)
	}

	overlayResults, err := migrateOverlays(
		registry,
		toKind,
		toCompiled,
		candidateSnap,
		opts.Target,
		newRef,
		newOverlayVer,
		migration.Spec.Steps,
		baseEffectiveSpecs,
		opts.Overlays,
	)
	if err != nil {
		return Result{}, err
	}

	dependents, err := scanDependents(store, registry, opts.Target, newRef)
	if err != nil {
		return Result{}, err
	}

	compatible := true
	for _, ovRes := range overlayResults {
		if !ovRes.Compatible {
			compatible = false
			break
		}
	}

	return Result{
		Migration:       artifact,
		TargetKind:      migration.Spec.TargetKind,
		FromKindVersion: migration.Spec.FromKindVersion,
		ToKindVersion:   migration.Spec.ToKindVersion,
		SourceRef:       opts.Target,
		TargetRef:       newRef,
		Compatible:      compatible,
		ContentHash:     contentHash,
		Definition:      newDef,
		FieldChanges:    fieldChanges,
		Overlays:        overlayResults,
		Dependents:      dependents,
	}, nil
}

func migrateOverlays(
	registry *engine.KindRegistry,
	toKind engine.Kind,
	toCompiled *engine.CompiledSchema,
	candidateSnap engine.Snapshot,
	oldTarget engine.Reference,
	newTarget engine.Reference,
	newOverlayVer string,
	steps []Step,
	baseEffectiveSpecs map[string][]byte,
	overlays []engine.Overlay,
) ([]OverlayResult, error) {
	sorted := make([]engine.Overlay, 0, len(overlays))
	seen := make(map[string]bool, len(overlays))
	for _, ov := range overlays {
		if err := engine.ValidateOverlayEnvelope(ov); err != nil {
			return nil, err
		}
		ovKey := overlayArtifact(ov)
		if ov.Spec.Target != oldTarget {
			return nil, newError(
				engine.CodeOverlayTargetMismatch,
				ovKey,
				"/spec/target",
				fmt.Sprintf("overlay targets %s, cannot migrate with %s", ov.Spec.Target.String(), oldTarget.String()),
			)
		}
		if seen[ovKey] {
			return nil, newError(CodeMigrationInvalid, ovKey, "", fmt.Sprintf("duplicate overlay %s", ovKey))
		}
		seen[ovKey] = true
		sorted = append(sorted, ov)
	}

	sort.Slice(sorted, func(i, j int) bool {
		return overlayArtifact(sorted[i]) < overlayArtifact(sorted[j])
	})

	results := make([]OverlayResult, 0, len(sorted))
	for _, ov := range sorted {
		ovKey := overlayArtifact(ov)
		if ov.Metadata.Version == newOverlayVer {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error: newError(
					CodeMigrationVersionConflict,
					ovKey,
					"/metadata/version",
					fmt.Sprintf("new overlay version %q must differ from source overlay version %q", newOverlayVer, ov.Metadata.Version),
				),
			})
			continue
		}

		changesObj, err := engine.DecodeJSONObject(ov.Spec.Changes)
		if err != nil {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error:         asEngineError(wrapError(engine.CodeOverlayInvalid, ovKey, "/spec/changes", "failed to decode overlay changes", err)),
			})
			continue
		}

		if err := applyStepsToOverlay(ovKey, changesObj, steps); err != nil {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error:         asEngineError(err),
			})
			continue
		}

		canonChangesBytes, err := engine.CanonicalMarshal(changesObj)
		if err != nil {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error:         asEngineError(wrapError(engine.CodeOverlayInvalid, ovKey, "/spec/changes", "failed to canonicalize migrated overlay changes", err)),
			})
			continue
		}

		retargeted := engine.Overlay{
			APIVersion: ov.APIVersion,
			Kind:       ov.Kind,
			Metadata: engine.Metadata{
				ID:      ov.Metadata.ID,
				Version: newOverlayVer,
			},
			Spec: engine.OverlaySpec{
				Target:  newTarget,
				Scope:   ov.Spec.Scope,
				Changes: json.RawMessage(canonChangesBytes),
			},
		}

		effSpec, _, err := engine.ApplyOverlay(toKind, toCompiled, candidateSnap, retargeted.Spec.Scope, retargeted)
		if err != nil {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error:         asEngineError(err),
			})
			continue
		}
		if err := registry.ValidateSpec(toKind.Metadata.ID, toKind.Metadata.Version, newTarget.String(), effSpec); err != nil {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error:         asEngineError(err),
			})
			continue
		}

		ovEffectiveSpecs := make(map[string][]byte, len(baseEffectiveSpecs))
		for k, v := range baseEffectiveSpecs {
			ovEffectiveSpecs[k] = v
		}
		ovEffectiveSpecs[newTarget.String()] = effSpec
		if err := engine.ValidateGraphConstraints(toKind, newTarget.String(), effSpec, ovEffectiveSpecs); err != nil {
			results = append(results, OverlayResult{
				SourceOverlay: ovKey,
				Compatible:    false,
				Error:         asEngineError(err),
			})
			continue
		}

		ovFieldChanges, err := diffOverlayChanges(ov, retargeted)
		if err != nil {
			return nil, err
		}

		results = append(results, OverlayResult{
			SourceOverlay:   ovKey,
			Compatible:      true,
			MigratedOverlay: &retargeted,
			FieldChanges:    ovFieldChanges,
		})
	}
	return results, nil
}

func diffOverlayChanges(beforeOv, afterOv engine.Overlay) ([]engine.FieldDiff, error) {
	beforeSynthetic := engine.Definition{
		Kind:     engine.OverlayType,
		Metadata: beforeOv.Metadata,
		Spec:     beforeOv.Spec.Changes,
	}
	afterSynthetic := engine.Definition{
		Kind:     engine.OverlayType,
		Metadata: afterOv.Metadata,
		Spec:     afterOv.Spec.Changes,
	}
	changes, err := engine.DiffDefinitions(beforeSynthetic, afterSynthetic)
	if err != nil {
		return nil, err
	}
	for i := range changes {
		changes[i].Path = "/spec/changes" + strings.TrimPrefix(changes[i].Path, "/spec")
	}
	if changes == nil {
		changes = make([]engine.FieldDiff, 0)
	}
	return changes, nil
}

func scanDependents(store *engine.DefinitionStore, registry *engine.KindRegistry, oldTarget, newTarget engine.Reference) ([]DependentImpact, error) {
	snaps := store.All()
	impacts := make([]DependentImpact, 0)
	for _, snap := range snaps {
		if snap.Definition.Ref() == oldTarget {
			continue
		}
		k, _, err := registry.Get(snap.Definition.Kind, snap.KindVersion)
		if err != nil {
			return nil, err
		}
		extracted, err := engine.ExtractReferences(k, snap.Definition.Ref().String(), snap.Definition.Spec)
		if err != nil {
			return nil, err
		}
		for _, ex := range extracted {
			if ex.Reference == oldTarget {
				impacts = append(impacts, DependentImpact{
					Definition:  snap.Definition.Ref(),
					KindVersion: snap.KindVersion,
					Path:        ex.Path,
					CurrentRef:  oldTarget,
					NewRef:      newTarget,
				})
			}
		}
	}

	sort.Slice(impacts, func(i, j int) bool {
		if impacts[i].Definition.String() != impacts[j].Definition.String() {
			return impacts[i].Definition.String() < impacts[j].Definition.String()
		}
		return impacts[i].Path < impacts[j].Path
	})
	return impacts, nil
}

func overlayArtifact(ov engine.Overlay) string {
	return fmt.Sprintf("%s/%s@%s", engine.OverlayType, ov.Metadata.ID, ov.Metadata.Version)
}

func asEngineError(err error) *engine.Error {
	if err == nil {
		return nil
	}
	var engErr *engine.Error
	if errors.As(err, &engErr) {
		cp := *engErr
		return &cp
	}
	return newError(CodeMigrationStepFailed, "", "", err.Error())
}
