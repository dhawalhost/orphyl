package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func TestOpReplaceValueAndBounds(t *testing.T) {
	reg := engine.NewKindRegistry()
	kind := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "routing_cfg", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Versioning: engine.VersioningUnversioned,
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["allowedRegions", "metadata"],
				"additionalProperties": false,
				"properties": {
					"allowedRegions": {
						"type": "array",
						"items": { "type": "string" }
					},
					"metadata": {
						"type": "object",
						"additionalProperties": { "type": "string" }
					},
					"notes": { "type": "string" }
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/allowedRegions", Operation: engine.OpReplaceValue},
				{Path: "/metadata", Operation: engine.OpReplaceValue},
				{Path: "/notes", Operation: engine.OpReplaceValue, AllowRemove: true},
			},
		},
	}
	if err := reg.Register(kind); err != nil {
		t.Fatalf("register kind: %v", err)
	}

	// Reject invalid combinations on replace-value
	minVal := 1.0
	for _, bad := range []engine.OverrideRule{
		{Path: "/a", Operation: engine.OpReplaceValue, Min: &minVal},
		{Path: "/a", Operation: engine.OpReplaceValue, KeyField: "id"},
		{Path: "/a", Operation: engine.OpReplaceValue, AdditionalProperties: true},
		{Path: "/a", Operation: engine.OpReplaceValue, AllowObjectValues: true},
	} {
		badKind := kind
		badKind.Metadata.ID = "bad_rv"
		badKind.Spec.Overrides = []engine.OverrideRule{bad}
		if err := reg.Register(badKind); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for invalid replace-value rule %+v, got %v", engine.CodeKindInvalid, bad, err)
		}
	}

	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "routing_cfg",
		Metadata:   engine.Metadata{ID: "default", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"allowedRegions":["us","eu"],"metadata":{"team":"core"},"notes":"initial"}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}

	// Replace array, object, and remove optional field via replace-value
	ov1 := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "eu-only", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "routing_cfg", ID: "default"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"allowedRegions":["eu","uk"],"metadata":{"team":"eu-platform","tier":"gold"},"notes":{"$op":"remove"}}`),
		},
	}

	resolved, err := engine.NewResolver(reg, store).Resolve(def.Ref(), engine.Scope{"region": "eu"}, []engine.Overlay{ov1})
	if err != nil {
		t.Fatalf("Resolve replace-value failed: %v", err)
	}
	rd := resolved.Definitions["routing_cfg/default"]
	var spec map[string]any
	if err := json.Unmarshal(rd.Definition.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	if _, hasNotes := spec["notes"]; hasNotes {
		t.Fatalf("expected notes to be removed by replace-value")
	}
	if p := rd.Provenance["/spec/allowedRegions/0"]; p.Source != engine.ProvenanceSourceOverlay || p.Overlay != "eu-only@1.0.0" {
		t.Fatalf("expected overlay provenance on replaced array element, got %+v", p)
	}
	if p := rd.Provenance["/spec/metadata/tier"]; p.Source != engine.ProvenanceSourceOverlay || p.Overlay != "eu-only@1.0.0" {
		t.Fatalf("expected overlay provenance on replaced object key, got %+v", p)
	}

	// No-op replace-value retains base provenance
	ovNoop := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "noop", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "routing_cfg", ID: "default"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"allowedRegions":["us","eu"]}`),
		},
	}
	resNoop, err := engine.NewResolver(reg, store).Resolve(def.Ref(), engine.Scope{"region": "eu"}, []engine.Overlay{ovNoop})
	if err != nil {
		t.Fatal(err)
	}
	if p := resNoop.Definitions["routing_cfg/default"].Provenance["/spec/allowedRegions"]; p.Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base provenance for no-op replace-value, got %+v", p)
	}

	// Schema violation on replace-value aborts atomically
	ovBadSchema := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "bad-type", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "routing_cfg", ID: "default"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"allowedRegions":[123]}`),
		},
	}
	if _, err := engine.NewResolver(reg, store).Resolve(def.Ref(), engine.Scope{"region": "eu"}, []engine.Overlay{ovBadSchema}); !engine.HasCode(err, engine.CodeSchemaValidationFailed) {
		t.Fatalf("expected %s for invalid array element type, got %v", engine.CodeSchemaValidationFailed, err)
	}
}

func TestRegisterGraphValidatorAndDecodeHelpers(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.RegisterGraphValidator(nil); !engine.HasCode(err, engine.CodeKindInvalid) {
		t.Fatalf("expected %s on nil graph validator, got %v", engine.CodeKindInvalid, err)
	}

	kinds := []engine.Kind{
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "step", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema:     json.RawMessage(`{"type":"object","required":["timeoutMs"],"properties":{"timeoutMs":{"type":"integer"}}}`),
				Overrides:  []engine.OverrideRule{{Path: "/timeoutMs", Operation: engine.OpReplaceScalar}},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "pipeline", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:     json.RawMessage(`{"type":"object","required":["slaMs","steps"],"properties":{"slaMs":{"type":"integer"},"steps":{"type":"array","items":{"type":"object"}}}}`),
				References: []engine.ReferenceRule{{Path: "/steps/*", TargetKind: "step", Required: true}},
			},
		},
	}
	for _, k := range kinds {
		if err := reg.Register(k); err != nil {
			t.Fatal(err)
		}
	}

	// Register cross-node invariant: sum of step timeoutMs <= pipeline slaMs
	if err := reg.RegisterGraphValidator(func(root engine.Reference, specs map[string][]byte) error {
		if root.Kind != "pipeline" {
			return nil
		}
		var pipe struct {
			SLAMs int                `json:"slaMs"`
			Steps []engine.Reference `json:"steps"`
		}
		if err := json.Unmarshal(specs[root.String()], &pipe); err != nil {
			return err
		}
		total := 0
		for _, sref := range pipe.Steps {
			var step struct {
				TimeoutMs int `json:"timeoutMs"`
			}
			if err := json.Unmarshal(specs[sref.String()], &step); err != nil {
				return err
			}
			total += step.TimeoutMs
		}
		if total > pipe.SLAMs {
			return fmt.Errorf("total step timeout %dms exceeds pipeline SLA %dms", total, pipe.SLAMs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "step",
		Metadata:   engine.Metadata{ID: "s1", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"timeoutMs":400}`),
	}); err != nil {
		t.Fatal(err)
	}
	s2Snap, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "step",
		Metadata:   engine.Metadata{ID: "s2", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"timeoutMs":500}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	pRef := engine.Reference{Kind: "pipeline", ID: "main", Version: "1.0.0"}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "pipeline",
		Metadata:   engine.Metadata{ID: "main", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"slaMs":1000,"steps":[{"kind":"step","id":"s1"},{"kind":"step","id":"s2"}]}`),
	}); err != nil {
		t.Fatal(err)
	}

	// Base graph passes (400 + 500 <= 1000)
	resolved, err := engine.NewResolver(reg, store).Resolve(pRef, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("expected base Resolve to pass GraphValidator, got %v", err)
	}

	// Typed decode helpers
	type stepSpec struct {
		TimeoutMs int `json:"timeoutMs"`
	}
	type matPipeline struct {
		SLAMs int        `json:"slaMs"`
		Steps []stepSpec `json:"steps"`
	}

	snapStep, err := engine.DecodeSnapshotSpec[stepSpec](s2Snap)
	if err != nil || snapStep.TimeoutMs != 500 {
		t.Fatalf("DecodeSnapshotSpec unexpected: %+v err=%v", snapStep, err)
	}
	resStep, err := engine.DecodeSpec[stepSpec](resolved, engine.Reference{Kind: "step", ID: "s1"})
	if err != nil || resStep.TimeoutMs != 400 {
		t.Fatalf("DecodeSpec unexpected: %+v err=%v", resStep, err)
	}
	matTyped, matGraph, err := engine.MaterializeInto[matPipeline](reg, resolved, engine.MaterializeOptions{})
	if err != nil {
		t.Fatalf("MaterializeInto failed: %v", err)
	}
	if matTyped.SLAMs != 1000 || len(matTyped.Steps) != 2 || matTyped.Steps[1].TimeoutMs != 500 {
		t.Fatalf("unexpected MaterializeInto result: %+v", matTyped)
	}
	if matGraph.Provenance["/spec/steps/1/timeoutMs"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("unexpected MaterializeInto provenance: %+v", matGraph.Provenance)
	}

	// Overlay pushing step s2 timeout to 700 (400 + 700 = 1100 > 1000) fails GraphValidator in Resolve
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "slow-s2", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "step", ID: "s2"},
			Scope:   engine.Scope{"env": "dev"},
			Changes: json.RawMessage(`{"timeoutMs":700}`),
		},
	}
	if _, err := engine.NewResolver(reg, store).Resolve(pRef, engine.Scope{"env": "dev"}, []engine.Overlay{ov}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s from GraphValidator post-overlay, got %v", engine.CodeConstraintViolation, err)
	}

	// ValidateGraphAll collects GraphValidator errors too
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "step",
		Metadata:   engine.Metadata{ID: "s2", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"timeoutMs":800}`),
	}); err != nil {
		t.Fatal(err)
	}
	allErrs := engine.ValidateGraphAll(store, reg, pRef)
	if len(allErrs) == 0 || !errors.Is(allErrs[0], allErrs[0]) || allErrs[0].Code != engine.CodeConstraintViolation {
		t.Fatalf("expected ValidateGraphAll to include GraphValidator violation, got %v", allErrs)
	}
}
