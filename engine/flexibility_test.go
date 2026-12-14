package engine_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func registerPolyBuilderKinds(t *testing.T) *engine.KindRegistry {
	t.Helper()
	reg := engine.NewKindRegistry()
	kinds := []engine.Kind{
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata: engine.Metadata{
				ID:          "variable",
				Version:     "1.0.0",
				Labels:      map[string]string{"layer": "leaf"},
				Annotations: map[string]string{"displayName": "Shared Variable"},
			},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema:     json.RawMessage(`{"type":"object","required":["default"],"properties":{"default":{"type":"string"}}}`),
				Overrides:  []engine.OverrideRule{{Path: "/default", Operation: engine.OpReplaceScalar}},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "field", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema:     json.RawMessage(`{"type":"object","required":["label","var"],"properties":{"label":{"type":"string"},"var":{"type":"object"}}}`),
				References: []engine.ReferenceRule{{Path: "/var", TargetKind: "variable", Required: true}},
				Overrides:  []engine.OverrideRule{{Path: "/label", Operation: engine.OpReplaceScalar}},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "section", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema:     json.RawMessage(`{"type":"object","required":["title","items"],"properties":{"title":{"type":"string"},"items":{"type":"array","items":{"type":"object"}}}}`),
				// Polymorphic items: a section can mix fields, nested sections, or any non-meta reference.
				References: []engine.ReferenceRule{{Path: "/items/*", TargetKinds: []string{"field", "section"}, Required: true}},
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "model", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:     json.RawMessage(`{"type":"object","required":["name","blocks","extra"],"properties":{"name":{"type":"string"},"blocks":{"type":"array","items":{"type":"object"}},"extra":{"type":"object"}}}`),
				References: []engine.ReferenceRule{{Path: "/blocks/*", TargetKinds: []string{"field", "section"}, Required: true}, {Path: "/extra", TargetKind: "*", Required: false}},
			},
		},
	}
	for _, k := range kinds {
		if err := reg.Register(k); err != nil {
			t.Fatalf("register %s@%s: %v", k.Metadata.ID, k.Metadata.Version, err)
		}
	}
	return reg
}

func TestPolymorphicReferencesAndWildcard(t *testing.T) {
	reg := registerPolyBuilderKinds(t)
	store := engine.NewDefinitionStore(reg)

	mustPut := func(def engine.Definition) {
		t.Helper()
		if _, err := store.Put(def); err != nil {
			t.Fatalf("Put(%s): %v", def.Ref().String(), err)
		}
	}

	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata:   engine.Metadata{ID: "currency", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"default":"USD"}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "amount", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"label":"Amount","var":{"kind":"variable","id":"currency"}}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "email", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"label":"Email","var":{"kind":"variable","id":"currency"}}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "section",
		Metadata:   engine.Metadata{ID: "payment", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"title":"Payment",
			"items":[
				{"kind":"field","id":"amount"}
			]
		}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "model",
		Metadata:   engine.Metadata{ID: "checkout", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"name":"Checkout",
			"blocks":[
				{"kind":"field","id":"email"},
				{"kind":"section","id":"payment"}
			],
			"extra":{"kind":"variable","id":"currency"}
		}`),
	})

	g, err := engine.BuildGraph(store, reg, engine.Reference{Kind: "model", ID: "checkout", Version: "1.0.0"})
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}
	if len(g.Nodes) != 5 {
		t.Fatalf("expected 5 nodes in polymorphic graph, got %d", len(g.Nodes))
	}

	// Wrong target kind (variable is not in field|section) -> CodeRefWrongKind
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "section",
		Metadata:   engine.Metadata{ID: "bad_section", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"title":"Bad","items":[{"kind":"variable","id":"currency"}]}`),
	})
	if _, err := engine.BuildGraph(store, reg, engine.Reference{Kind: "section", ID: "bad_section"}); !engine.HasCode(err, engine.CodeRefWrongKind) {
		t.Fatalf("expected %s for disallowed polymorphic kind, got %v", engine.CodeRefWrongKind, err)
	}

	// PinDefinitionReferences works with polymorphic rules
	pinKind := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "poly_strict_holder", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:     json.RawMessage(`{"type":"object","properties":{"targets":{"type":"array"}}}`),
			References: []engine.ReferenceRule{{Path: "/targets/*", TargetKinds: []string{"field", "model"}, Required: true}},
		},
	}
	if err := reg.Register(pinKind); err != nil {
		t.Fatal(err)
	}
	pinned, err := engine.PinDefinitionReferences(reg, engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "poly_strict_holder",
		Metadata:   engine.Metadata{ID: "h", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"targets":[{"kind":"field","id":"email"},{"kind":"model","id":"checkout"}]}`),
	}, func(kind, id string) (string, error) {
		if kind != "model" {
			t.Fatalf("unexpected resolveVersion call for %s/%s", kind, id)
		}
		return "1.0.0", nil
	})
	if err != nil {
		t.Fatalf("PinDefinitionReferences polymorphic failed: %v", err)
	}
	if !strings.Contains(string(pinned.Spec), `"version":"1.0.0"`) {
		t.Fatalf("expected pinned model version in spec: %s", pinned.Spec)
	}
}

func TestReferenceRuleValidationErrors(t *testing.T) {
	reg := engine.NewKindRegistry()
	cases := []struct {
		name string
		rule engine.ReferenceRule
	}{
		{name: "both set", rule: engine.ReferenceRule{Path: "/a", TargetKind: "x", TargetKinds: []string{"y"}}},
		{name: "neither set", rule: engine.ReferenceRule{Path: "/a"}},
		{name: "duplicate in target_kinds", rule: engine.ReferenceRule{Path: "/a", TargetKinds: []string{"x", "x"}}},
		{name: "wildcard mixed in target_kinds", rule: engine.ReferenceRule{Path: "/a", TargetKinds: []string{"*", "x"}}},
		{name: "meta-kind Kind in target_kinds", rule: engine.ReferenceRule{Path: "/a", TargetKinds: []string{engine.KindType}}},
		{name: "meta-kind Bundle in target_kind", rule: engine.ReferenceRule{Path: "/a", TargetKind: engine.BundleType}},
		{name: "invalid ident in target_kinds", rule: engine.ReferenceRule{Path: "/a", TargetKinds: []string{"bad/kind"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := reg.Register(engine.Kind{
				APIVersion: engine.APIVersionV1,
				Kind:       engine.KindType,
				Metadata:   engine.Metadata{ID: "k", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:     json.RawMessage(`{"type":"object"}`),
					References: []engine.ReferenceRule{tc.rule},
				},
			})
			if !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("expected %s, got %v", engine.CodeKindInvalid, err)
			}
		})
	}
}

func TestMetadataLabelsAnnotationsAndImmutability(t *testing.T) {
	reg := registerPolyBuilderKinds(t)
	store := engine.NewDefinitionStore(reg)

	labels := map[string]string{"domain": "billing", "tier": "core"}
	annotations := map[string]string{"displayName": "Currency Variable", "docs.url": "https://orphyl.dev"}
	snap, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata: engine.Metadata{
			ID:          "currency",
			KindVersion: "1.0.0",
			Labels:      labels,
			Annotations: annotations,
		},
		Spec: json.RawMessage(`{"default":"USD"}`),
	})
	if err != nil {
		t.Fatalf("Put with labels/annotations failed: %v", err)
	}

	// Mutating caller maps must not mutate stored snapshot.
	labels["domain"] = "mutated"
	annotations["displayName"] = "Mutated"
	got, err := store.Get(engine.Reference{Kind: "variable", ID: "currency"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Definition.Metadata.Labels["domain"] != "billing" || got.Definition.Metadata.Annotations["displayName"] != "Currency Variable" {
		t.Fatalf("stored metadata mutated via caller map: %+v", got.Definition.Metadata)
	}
	if snap.ContentHash != got.ContentHash {
		t.Fatalf("content hash mismatch after caller map mutation")
	}

	// Labels/Annotations survive FreezeBundle + VerifyBundle.
	bundle, err := engine.FreezeBundle(store, reg, engine.Reference{Kind: "variable", ID: "currency"})
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.VerifyBundle(bundle); err != nil {
		t.Fatalf("VerifyBundle failed: %v", err)
	}

	// Invalid label key/value and invalid annotation key are rejected.
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata:   engine.Metadata{ID: "bad1", KindVersion: "1.0.0", Labels: map[string]string{"bad/key": "v"}},
		Spec:       json.RawMessage(`{"default":"USD"}`),
	}); !engine.HasCode(err, engine.CodeDefInvalid) {
		t.Fatalf("expected %s for bad label key, got %v", engine.CodeDefInvalid, err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata:   engine.Metadata{ID: "bad2", KindVersion: "1.0.0", Labels: map[string]string{"tier": " padded "}},
		Spec:       json.RawMessage(`{"default":"USD"}`),
	}); !engine.HasCode(err, engine.CodeDefInvalid) {
		t.Fatalf("expected %s for padded label value, got %v", engine.CodeDefInvalid, err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata:   engine.Metadata{ID: "bad3", KindVersion: "1.0.0", Annotations: map[string]string{"bad key": "ok"}},
		Spec:       json.RawMessage(`{"default":"USD"}`),
	}); !engine.HasCode(err, engine.CodeDefInvalid) {
		t.Fatalf("expected %s for annotation key with space, got %v", engine.CodeDefInvalid, err)
	}
}

func TestMaterializeAndFindDependents(t *testing.T) {
	reg := registerPolyBuilderKinds(t)
	store := engine.NewDefinitionStore(reg)

	mustPut := func(def engine.Definition) {
		t.Helper()
		if _, err := store.Put(def); err != nil {
			t.Fatalf("Put(%s): %v", def.Ref().String(), err)
		}
	}

	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "variable",
		Metadata:   engine.Metadata{ID: "currency", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"default":"USD"}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "email", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"label":"Email","var":{"kind":"variable","id":"currency"}}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "field",
		Metadata:   engine.Metadata{ID: "amount", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"label":"Amount","var":{"kind":"variable","id":"currency"}}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "section",
		Metadata:   engine.Metadata{ID: "payment", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"title":"Payment","items":[{"kind":"field","id":"amount"}]}`),
	})
	mustPut(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "model",
		Metadata:   engine.Metadata{ID: "checkout", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"name":"Checkout",
			"blocks":[
				{"kind":"field","id":"email"},
				{"kind":"section","id":"payment"}
			],
			"extra":{"kind":"variable","id":"currency"}
		}`),
	})

	// Apply an overlay to field/email and resolve.
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "eu-email", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "field", ID: "email"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"label":"Email Address (EU)"}`),
		},
	}
	root := engine.Reference{Kind: "model", ID: "checkout", Version: "1.0.0"}
	resolved, err := engine.NewResolver(reg, store).Resolve(root, engine.Scope{"region": "eu"}, []engine.Overlay{ov})
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}

	// Full Materialize with RefAnnotationKey.
	mat, err := engine.Materialize(reg, resolved, engine.MaterializeOptions{RefAnnotationKey: "$ref"})
	if err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}

	var tree map[string]any
	if err := json.Unmarshal(mat.Spec, &tree); err != nil {
		t.Fatal(err)
	}
	blocks := tree["blocks"].([]any)
	firstBlock := blocks[0].(map[string]any)
	if firstBlock["label"] != "Email Address (EU)" || firstBlock["$ref"] != "field/email" {
		t.Fatalf("unexpected materialized first block: %v", firstBlock)
	}
	secondBlock := blocks[1].(map[string]any)
	nestedField := secondBlock["items"].([]any)[0].(map[string]any)
	nestedVar := nestedField["var"].(map[string]any)
	if nestedVar["default"] != "USD" || nestedVar["$ref"] != "variable/currency" {
		t.Fatalf("unexpected nested materialized variable: %v", nestedVar)
	}

	// Verify remapped RFC 6901 provenance on overlaid leaf inside nested block.
	provPath := "/spec/blocks/0/label"
	if p, ok := mat.Provenance[provPath]; !ok || p.Source != engine.ProvenanceSourceOverlay || p.Overlay != "eu-email@1.0.0" {
		t.Fatalf("expected overlay provenance at %s, got %+v (ok=%v)", provPath, p, ok)
	}
	deepProvPath := "/spec/blocks/1/items/0/var/default"
	if p, ok := mat.Provenance[deepProvPath]; !ok || p.Source != engine.ProvenanceSourceBase || p.Definition != "variable/currency" {
		t.Fatalf("expected base provenance at %s, got %+v (ok=%v)", deepProvPath, p, ok)
	}

	// MaxDepth=1 expands direct blocks/extra only, leaving section/payment's /items/0 as raw ref.
	matD1, err := engine.Materialize(reg, resolved, engine.MaterializeOptions{MaxDepth: 1})
	if err != nil {
		t.Fatalf("Materialize MaxDepth=1 failed: %v", err)
	}
	var treeD1 map[string]any
	if err := json.Unmarshal(matD1.Spec, &treeD1); err != nil {
		t.Fatal(err)
	}
	secD1 := treeD1["blocks"].([]any)[1].(map[string]any)
	unexpandedItem := secD1["items"].([]any)[0].(map[string]any)
	if unexpandedItem["kind"] != "field" || unexpandedItem["id"] != "amount" {
		t.Fatalf("expected unexpanded field ref at depth 2, got %v", unexpandedItem)
	}

	// ExcludeKinds prevents expanding variable.
	matEx, err := engine.Materialize(reg, resolved, engine.MaterializeOptions{ExcludeKinds: []string{"variable"}})
	if err != nil {
		t.Fatalf("Materialize ExcludeKinds failed: %v", err)
	}
	var treeEx map[string]any
	if err := json.Unmarshal(matEx.Spec, &treeEx); err != nil {
		t.Fatal(err)
	}
	extraEx := treeEx["extra"].(map[string]any)
	if extraEx["kind"] != "variable" || extraEx["id"] != "currency" {
		t.Fatalf("expected excluded variable ref to stay unexpanded, got %v", extraEx)
	}

	// Input resolved graph remains untouched (still holds raw reference stubs).
	var origModel map[string]any
	if err := json.Unmarshal(resolved.Definitions[root.String()].Definition.Spec, &origModel); err != nil {
		t.Fatal(err)
	}
	if origBlock := origModel["blocks"].([]any)[0].(map[string]any); origBlock["kind"] != "field" {
		t.Fatalf("Materialize mutated input ResolvedGraph: %v", origBlock)
	}

	// Reverse impact analysis: FindDependents on variable/currency.
	report, err := store.FindDependents(engine.Reference{Kind: "variable", ID: "currency"})
	if err != nil {
		t.Fatalf("FindDependents failed: %v", err)
	}
	if len(report.Direct) != 3 {
		t.Fatalf("expected 3 direct dependents on variable/currency, got %d (%+v)", len(report.Direct), report.Direct)
	}
	// Transitive dependents should include field/amount, field/email, section/payment, model/checkout@1.0.0.
	if len(report.Transitive) != 4 {
		t.Fatalf("expected 4 transitive dependents on variable/currency, got %d (%+v)", len(report.Transitive), report.Transitive)
	}
	if report.Transitive[2].String() != "model/checkout@1.0.0" {
		t.Fatalf("unexpected sorted transitive list: %+v", report.Transitive)
	}

	// Zero-dependent root returns empty slices cleanly.
	emptyReport, err := store.FindDependents(root)
	if err != nil {
		t.Fatalf("FindDependents on root failed: %v", err)
	}
	if len(emptyReport.Direct) != 0 || len(emptyReport.Transitive) != 0 {
		t.Fatalf("expected zero dependents on root, got %+v", emptyReport)
	}
}
