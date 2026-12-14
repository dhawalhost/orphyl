package engine_test

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func mustRegisterJSONBuilderKinds(t *testing.T, reg *engine.KindRegistry) {
	t.Helper()
	minLen := 1.0
	maxLen := 200.0
	kinds := []engine.Kind{
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "variable", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema: json.RawMessage(`{
					"type": "object",
					"required": ["values"],
					"additionalProperties": false,
					"properties": {
						"values": {
							"type": "object",
							"additionalProperties": { "type": "string" }
						}
					}
				}`),
				Overrides: []engine.OverrideRule{
					{Path: "/values", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true, AllowRemove: true},
				},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "field", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema: json.RawMessage(`{
					"type": "object",
					"required": ["label", "maxLength", "varGroup", "defaultKey"],
					"additionalProperties": false,
					"properties": {
						"label": { "type": "string" },
						"maxLength": { "type": "integer" },
						"varGroup": {
							"type": "object",
							"required": ["kind", "id"],
							"properties": {
								"kind": { "type": "string" },
								"id": { "type": "string" }
							}
						},
						"defaultKey": { "type": "string" }
					}
				}`),
				References: []engine.ReferenceRule{
					{Path: "/varGroup", TargetKind: "variable", Required: true},
				},
				Overrides: []engine.OverrideRule{
					{Path: "/label", Operation: engine.OpReplaceScalar},
					{Path: "/maxLength", Operation: engine.OpReplaceScalar, Min: &minLen, Max: &maxLen},
				},
				Constraints: []engine.ConstraintRule{
					{
						Type:       engine.ConstraintRefMemberOf,
						Path:       "/defaultKey",
						RefPath:    "/varGroup",
						TargetPath: "/values/@keys",
					},
				},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "section", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema: json.RawMessage(`{
					"type": "object",
					"required": ["title", "fields"],
					"additionalProperties": false,
					"properties": {
						"title": { "type": "string" },
						"fields": {
							"type": "array",
							"items": { "type": "object" }
						}
					}
				}`),
				References: []engine.ReferenceRule{
					{Path: "/fields/*", TargetKind: "field", Required: true},
				},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "submodel", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema: json.RawMessage(`{
					"type": "object",
					"required": ["name", "sections"],
					"additionalProperties": false,
					"properties": {
						"name": { "type": "string" },
						"sections": {
							"type": "array",
							"items": { "type": "object" }
						}
					}
				}`),
				References: []engine.ReferenceRule{
					{Path: "/sections/*", TargetKind: "section", Required: true},
				},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "model", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningStrict,
				Schema: json.RawMessage(`{
					"type": "object",
					"required": ["title", "submodels"],
					"additionalProperties": false,
					"properties": {
						"title": { "type": "string" },
						"submodels": {
							"type": "array",
							"items": { "type": "object" }
						}
					}
				}`),
				References: []engine.ReferenceRule{
					{Path: "/submodels/*", TargetKind: "submodel", Required: true},
				},
			},
		},
	}

	for _, k := range kinds {
		if err := reg.Register(k); err != nil {
			t.Fatalf("register %s@%s: %v", k.Metadata.ID, k.Metadata.Version, err)
		}
	}
}

func TestJSONBuilderUnversionedLeavesAndFrozenBundles(t *testing.T) {
	reg := engine.NewKindRegistry()
	mustRegisterJSONBuilderKinds(t, reg)
	store := engine.NewDefinitionStore(reg)

	mustPut := func(def engine.Definition) engine.Snapshot {
		t.Helper()
		snap, err := store.Put(def)
		if err != nil {
			t.Fatalf("Put(%s): %v", def.Ref().String(), err)
		}
		return snap
	}

	// Unversioned leaves omit metadata.version.
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata:   engine.Metadata{ID: "currencies", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"values":{"USD":"US Dollar","EUR":"Euro"}}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "billing_currency", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"label": "Currency",
			"maxLength": 3,
			"varGroup": {"kind": "variable", "id": "currencies"},
			"defaultKey": "USD"
		}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "section",
		Metadata:   engine.Metadata{ID: "billing", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"title": "Billing Info",
			"fields": [{"kind": "field", "id": "billing_currency"}]
		}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "submodel",
		Metadata:   engine.Metadata{ID: "checkout_address", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"name": "Checkout Address",
			"sections": [{"kind": "section", "id": "billing"}]
		}`),
	})
	// Final model IS strictly versioned.
	modelV1 := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "model",
		Metadata:   engine.Metadata{ID: "checkout", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"title": "Checkout Form",
			"submodels": [{"kind": "submodel", "id": "checkout_address"}]
		}`),
	}
	mustPut(modelV1)

	rootV1 := modelV1.Ref()
	if rootV1.String() != "model/checkout@1.0.0" {
		t.Fatalf("unexpected strict ref string: %q", rootV1.String())
	}

	// Edit unversioned leaf in place WITHOUT bumping model/checkout@1.0.0.
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "billing_currency", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"label": "Billing Currency",
			"maxLength": 10,
			"varGroup": {"kind": "variable", "id": "currencies"},
			"defaultKey": "EUR"
		}`),
	})

	// Live resolution picks up the updated leaf + allows overlays targeting unversioned nodes.
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "eu-label", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "field", ID: "billing_currency"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"label": "Currency (EU)"}`),
		},
	}

	liveResolver := engine.NewResolver(reg, store)
	liveResolved, err := liveResolver.Resolve(rootV1, engine.Scope{"region": "eu"}, []engine.Overlay{ov})
	if err != nil {
		t.Fatalf("live Resolve failed: %v", err)
	}
	fieldNode := liveResolved.Definitions["field/billing_currency"]
	if fieldNode.Provenance["/spec/label"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance on unversioned field label, got %+v", fieldNode.Provenance["/spec/label"])
	}
	if fieldNode.Provenance["/spec/defaultKey"].Source != engine.ProvenanceSourceBase || fieldNode.Provenance["/spec/defaultKey"].Definition != "field/billing_currency" {
		t.Fatalf("expected base provenance on field/billing_currency, got %+v", fieldNode.Provenance["/spec/defaultKey"])
	}

	// Freeze v1.0.0 into an immutable Bundle.
	bundleV1, err := engine.FreezeBundle(store, reg, rootV1)
	if err != nil {
		t.Fatalf("FreezeBundle v1 failed: %v", err)
	}
	if err := engine.VerifyBundle(bundleV1); err != nil {
		t.Fatalf("VerifyBundle v1 failed: %v", err)
	}
	// Pretty-printed JSON round-trip still verifies cleanly.
	prettyJSON, err := json.MarshalIndent(bundleV1, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent bundle: %v", err)
	}
	var reloadedV1 engine.Bundle
	if err := json.Unmarshal(prettyJSON, &reloadedV1); err != nil {
		t.Fatalf("Unmarshal bundle: %v", err)
	}
	if err := engine.VerifyBundle(reloadedV1); err != nil {
		t.Fatalf("VerifyBundle after pretty JSON round-trip failed: %v", err)
	}

	// Mutate unversioned leaves in the live store for v2.0.0.
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "billing_currency", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"label": "Settlement Currency",
			"maxLength": 12,
			"varGroup": {"kind": "variable", "id": "currencies"},
			"defaultKey": "USD"
		}`),
	})
	modelV2 := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "model",
		Metadata:   engine.Metadata{ID: "checkout", Version: "2.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"title": "Checkout Form v2",
			"submodels": [{"kind": "submodel", "id": "checkout_address"}]
		}`),
	}
	mustPut(modelV2)
	bundleV2, err := engine.FreezeBundle(store, reg, modelV2.Ref())
	if err != nil {
		t.Fatalf("FreezeBundle v2 failed: %v", err)
	}

	// Resolving from frozen bundleV1.Reader() stays 100% isolated from live mutations!
	frozenV1Resolved, err := engine.NewResolver(reg, reloadedV1.Reader()).Resolve(rootV1, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve on bundleV1.Reader() failed: %v", err)
	}
	var frozenFieldSpec map[string]any
	if err := json.Unmarshal(frozenV1Resolved.Definitions["field/billing_currency"].Definition.Spec, &frozenFieldSpec); err != nil {
		t.Fatal(err)
	}
	if frozenFieldSpec["label"] != "Billing Currency" || frozenFieldSpec["defaultKey"] != "EUR" {
		t.Fatalf("frozen v1 bundle leaked live mutations: %v", frozenFieldSpec)
	}

	// DiffGraphs across frozen v1 and v2 bundles detects both model and unversioned leaf changes.
	frozenV2Resolved, err := engine.NewResolver(reg, bundleV2.Reader()).Resolve(modelV2.Ref(), engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve on bundleV2.Reader() failed: %v", err)
	}
	diff, err := engine.DiffGraphs(frozenV1Resolved, frozenV2Resolved)
	if err != nil {
		t.Fatalf("DiffGraphs failed: %v", err)
	}
	if !diff.Changed {
		t.Fatalf("expected DiffGraphs between frozen v1 and v2 to show changes")
	}
}

func TestVersioningValidationAndErrorCases(t *testing.T) {
	t.Run("Kind registry rejects invalid versioning and mixed modes", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		badKind := engine.Kind{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "field", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: "floating",
				Schema:     json.RawMessage(`{"type":"object"}`),
			},
		}
		if err := reg.Register(badKind); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for bad versioning mode, got %v", engine.CodeKindInvalid, err)
		}

		// Reserved Bundle meta-kind ID
		bundleKind := badKind
		bundleKind.Metadata.ID = engine.BundleType
		bundleKind.Spec.Versioning = ""
		if err := reg.Register(bundleKind); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for reserved Bundle kind ID, got %v", engine.CodeKindInvalid, err)
		}

		// Mix unversioned 1.0.0 and strict 2.0.0 under same Kind ID
		uKind := badKind
		uKind.Spec.Versioning = engine.VersioningUnversioned
		if err := reg.Register(uKind); err != nil {
			t.Fatalf("register unversioned 1.0.0: %v", err)
		}
		sKind := uKind
		sKind.Metadata.Version = "2.0.0"
		sKind.Spec.Versioning = engine.VersioningStrict
		if err := reg.Register(sKind); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s when mixing versioning modes across versions, got %v", engine.CodeKindInvalid, err)
		}
	})

	t.Run("Store enforces version presence/absence and atomic unversioned updates", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		mustRegisterJSONBuilderKinds(t, reg)
		store := engine.NewDefinitionStore(reg)

		// Unversioned definition must omit metadata.version
		_, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "variable",
			Metadata:   engine.Metadata{ID: "vars", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"values":{"a":"1"}}`),
		})
		if !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s when unversioned def sets version, got %v", engine.CodeDefInvalid, err)
		}

		// Strict definition still requires metadata.version and remains immutable
		_, err = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "model",
			Metadata:   engine.Metadata{ID: "m1", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"title":"x","submodels":[]}`),
		})
		if !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s when strict def omits version, got %v", engine.CodeDefInvalid, err)
		}

		// Valid unversioned Put followed by invalid update must leave prior snapshot untouched
		orig, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "variable",
			Metadata:   engine.Metadata{ID: "vars", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"values":{"a":"1"}}`),
		})
		if err != nil {
			t.Fatalf("initial unversioned Put failed: %v", err)
		}
		_, err = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "variable",
			Metadata:   engine.Metadata{ID: "vars", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"values":{"a":123}}`), // schema violation: expects string
		})
		if !engine.HasCode(err, engine.CodeSchemaValidationFailed) {
			t.Fatalf("expected %s on invalid unversioned update, got %v", engine.CodeSchemaValidationFailed, err)
		}
		got, err := store.Get(engine.Reference{Kind: "variable", ID: "vars"})
		if err != nil {
			t.Fatalf("Get after failed update: %v", err)
		}
		if got.ContentHash != orig.ContentHash {
			t.Fatalf("failed unversioned update corrupted stored snapshot")
		}
	})

	t.Run("References enforce versioning rules and cross-definition ref-member-of fails cleanly", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		mustRegisterJSONBuilderKinds(t, reg)
		store := engine.NewDefinitionStore(reg)

		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "variable",
			Metadata:   engine.Metadata{ID: "currencies", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"values":{"USD":"US Dollar"}}`),
		}); err != nil {
			t.Fatal(err)
		}

		// Versioned reference to unversioned kind -> CodeRefInvalidVersion
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "field",
			Metadata:   engine.Metadata{ID: "f_ver_ref", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"label":"L","maxLength":5,"varGroup":{"kind":"variable","id":"currencies","version":"1.0.0"},"defaultKey":"USD"}`),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := engine.BuildGraph(store, reg, engine.Reference{Kind: "field", ID: "f_ver_ref"}); !engine.HasCode(err, engine.CodeRefInvalidVersion) {
			t.Fatalf("expected %s for versioned ref to unversioned kind, got %v", engine.CodeRefInvalidVersion, err)
		}

		// Unversioned reference to strict kind -> CodeRefMalformed
		strictHolder := engine.Kind{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "holder", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:     json.RawMessage(`{"type":"object","required":["m"],"properties":{"m":{"type":"object"}}}`),
				References: []engine.ReferenceRule{{Path: "/m", TargetKind: "model", Required: true}},
			},
		}
		if err := reg.Register(strictHolder); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "holder",
			Metadata:   engine.Metadata{ID: "h1", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"m":{"kind":"model","id":"checkout"}}`),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := engine.BuildGraph(store, reg, engine.Reference{Kind: "holder", ID: "h1", Version: "1.0.0"}); !engine.HasCode(err, engine.CodeRefMalformed) {
			t.Fatalf("expected %s for unversioned ref to strict kind, got %v", engine.CodeRefMalformed, err)
		}

		// Invalid defaultKey vs unversioned variable -> CodeConstraintViolation
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "field",
			Metadata:   engine.Metadata{ID: "f_bad_key", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"label":"L","maxLength":5,"varGroup":{"kind":"variable","id":"currencies"},"defaultKey":"JPY"}`),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := engine.BuildGraph(store, reg, engine.Reference{Kind: "field", ID: "f_bad_key"}); !engine.HasCode(err, engine.CodeConstraintViolation) {
			t.Fatalf("expected %s on invalid ref-member-of against unversioned target, got %v", engine.CodeConstraintViolation, err)
		}
	})

	t.Run("ParseAnyReference and PinDefinitionReferences", func(t *testing.T) {
		ref, err := engine.ParseAnyReference("field/billing_currency")
		if err != nil || !ref.IsUnversioned() || ref.String() != "field/billing_currency" {
			t.Fatalf("unexpected ParseAnyReference result: ref=%+v err=%v", ref, err)
		}
		sref, err := engine.ParseAnyReference("model/checkout@1.0.0")
		if err != nil || sref.IsUnversioned() || sref.String() != "model/checkout@1.0.0" {
			t.Fatalf("unexpected ParseAnyReference strict result: ref=%+v err=%v", sref, err)
		}
		for _, bad := range []string{"", "field", "/id", "field/", "a/b/c", "field/id@latest", "field/id@"} {
			if _, err := engine.ParseAnyReference(bad); err == nil {
				t.Fatalf("expected ParseAnyReference(%q) to fail", bad)
			}
		}

		reg := engine.NewKindRegistry()
		mustRegisterJSONBuilderKinds(t, reg)
		if err := reg.Register(engine.Kind{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "mixed_root", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema: json.RawMessage(`{"type":"object","required":["f","m"],"properties":{"f":{"type":"object"},"m":{"type":"object"}}}`),
				References: []engine.ReferenceRule{
					{Path: "/f", TargetKind: "field", Required: true},
					{Path: "/m", TargetKind: "model", Required: true},
				},
			},
		}); err != nil {
			t.Fatal(err)
		}

		def := engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "mixed_root",
			Metadata:   engine.Metadata{ID: "r1", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"f":{"kind":"field","id":"email"},"m":{"kind":"model","id":"checkout"}}`),
		}
		calls := 0
		pinned, err := engine.PinDefinitionReferences(reg, def, func(kind, id string) (string, error) {
			calls++
			if kind != "model" {
				t.Fatalf("PinDefinitionReferences should not resolve unversioned kind %q", kind)
			}
			return "1.0.0", nil
		})
		if err != nil {
			t.Fatalf("PinDefinitionReferences failed: %v", err)
		}
		if calls != 1 {
			t.Fatalf("expected 1 resolveVersion call, got %d", calls)
		}
		if got := string(pinned.Spec); got != `{"f":{"id":"email","kind":"field"},"m":{"id":"checkout","kind":"model","version":"1.0.0"}}` {
			t.Fatalf("unexpected pinned spec: %s", got)
		}
	})

	t.Run("VerifyBundle detects tampering", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		mustRegisterJSONBuilderKinds(t, reg)
		store := engine.NewDefinitionStore(reg)
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "variable",
			Metadata:   engine.Metadata{ID: "c", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"values":{"USD":"Dollar"}}`),
		}); err != nil {
			t.Fatal(err)
		}
		b, err := engine.FreezeBundle(store, reg, engine.Reference{Kind: "variable", ID: "c"})
		if err != nil {
			t.Fatal(err)
		}

		tampered := b
		tampered.Snapshots = map[string]engine.Snapshot{"variable/c": b.Snapshots["variable/c"]}
		snap := tampered.Snapshots["variable/c"]
		snap.Definition.Spec = json.RawMessage(`{"values":{"USD":"Tampered"}}`)
		tampered.Snapshots["variable/c"] = snap
		if err := engine.VerifyBundle(tampered); !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s on tampered snapshot spec, got %v", engine.CodeDefInvalid, err)
		}

		tamperedHash := b
		tamperedHash.ContentHash = "deadbeef"
		if err := engine.VerifyBundle(tamperedHash); !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s on tampered bundle hash, got %v", engine.CodeDefInvalid, err)
		}

		missingRoot := b
		missingRoot.Snapshots = map[string]engine.Snapshot{}
		if err := engine.VerifyBundle(missingRoot); !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s on empty snapshots, got %v", engine.CodeDefInvalid, err)
		}
	})

	t.Run("Concurrent unversioned Put Get Resolve FreezeBundle", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		mustRegisterJSONBuilderKinds(t, reg)
		store := engine.NewDefinitionStore(reg)
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "variable",
			Metadata:   engine.Metadata{ID: "v", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"values":{"USD":"0"}}`),
		}); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			i := i
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 10; j++ {
					_, err := store.Put(engine.Definition{
						APIVersion: engine.APIVersionV1,
						Kind:       "variable",
						Metadata:   engine.Metadata{ID: "v", KindVersion: "1.0.0"},
						Spec:       json.RawMessage(fmt.Sprintf(`{"values":{"USD":"%d-%d"}}`, i, j)),
					})
					if err != nil {
						t.Errorf("concurrent Put failed: %v", err)
						return
					}
					if _, err := store.Get(engine.Reference{Kind: "variable", ID: "v"}); err != nil {
						t.Errorf("concurrent Get failed: %v", err)
						return
					}
					if _, err := engine.FreezeBundle(store, reg, engine.Reference{Kind: "variable", ID: "v"}); err != nil {
						t.Errorf("concurrent FreezeBundle failed: %v", err)
						return
					}
				}
			}()
		}
		wg.Wait()
	})
}
