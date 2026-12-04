package engine_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func setupMultiTargetFixture(t *testing.T) (*engine.KindRegistry, *engine.DefinitionStore, engine.Reference, engine.Reference, engine.Reference) {
	t.Helper()
	reg := engine.NewKindRegistry()

	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "limit", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["rps", "enabled", "tag"],
				"properties": {
					"rps": {"type": "integer"},
					"enabled": {"type": "boolean"},
					"tag": {"type": "string"}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/rps", Operation: engine.OpReplaceScalar},
				{Path: "/enabled", Operation: engine.OpReplaceScalar},
				{Path: "/tag", Operation: engine.OpReplaceScalar},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "labels", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["entries"],
				"properties": {
					"entries": {
						"type": "object",
						"additionalProperties": {"type": "string"}
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/entries", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "gateway", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["limit", "labels"],
				"properties": {
					"limit": {"type": "object"},
					"labels": {"type": "object"}
				}
			}`),
			References: []engine.ReferenceRule{
				{Path: "/limit", TargetKind: "limit", Required: true},
				{Path: "/labels", TargetKind: "labels", Required: true},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	lim := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "limit",
		Metadata: engine.Metadata{ID: "std", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"rps":100,"enabled":true,"tag":"base"}`),
	}
	lbl := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "labels",
		Metadata: engine.Metadata{ID: "base_labels", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"entries":{"tier":"free"}}`),
	}
	gw := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "gateway",
		Metadata: engine.Metadata{ID: "edge", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"limit":{"kind":"limit","id":"std","version":"1.0.0"},"labels":{"kind":"labels","id":"base_labels","version":"1.0.0"}}`),
	}
	for _, d := range []engine.Definition{lim, lbl, gw} {
		if _, err := store.Put(d); err != nil {
			t.Fatal(err)
		}
	}

	return reg, store, gw.Ref(), lim.Ref(), lbl.Ref()
}

func TestMultiTargetOverlaysAndSameTargetStackingRejection(t *testing.T) {
	reg, store, gwRef, limRef, lblRef := setupMultiTargetFixture(t)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "pro"}

	ovLim := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "ov-lim", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: limRef, Scope: scope, Changes: json.RawMessage(`{"rps":500,"enabled":false,"tag":""}`)},
	}
	ovLbl := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "ov-lbl", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: lblRef, Scope: scope, Changes: json.RawMessage(`{"entries":{"tier":"pro","region":"us"}}`)},
	}

	t.Run("non-overlapping overlays on distinct nodes succeed deterministically regardless of slice order", func(t *testing.T) {
		resA, err := resolver.Resolve(gwRef, scope, []engine.Overlay{ovLim, ovLbl})
		if err != nil {
			t.Fatalf("resolve [ovLim, ovLbl] failed: %v", err)
		}
		resB, err := resolver.Resolve(gwRef, scope, []engine.Overlay{ovLbl, ovLim})
		if err != nil {
			t.Fatalf("resolve [ovLbl, ovLim] failed: %v", err)
		}

		bA, _ := json.Marshal(resA)
		bB, _ := json.Marshal(resB)
		if !bytes.Equal(bA, bB) {
			t.Fatalf("multi-target overlay output depends on slice order:\nA=%s\nB=%s", bA, bB)
		}
		if resA.Definitions[limRef.String()].Provenance["/spec/rps"].Overlay != "ov-lim@1.0.0" {
			t.Fatalf("expected ov-lim provenance on limit")
		}
		if resA.Definitions[lblRef.String()].Provenance["/spec/entries/region"].Overlay != "ov-lbl@1.0.0" {
			t.Fatalf("expected ov-lbl provenance on labels")
		}
	})

	t.Run("two distinct overlays targeting the same definition stack in slice order", func(t *testing.T) {
		ovLim2 := ovLim
		ovLim2.Metadata.ID = "ov-lim-2"
		ovLim2.Spec.Changes = json.RawMessage(`{"rps":999}`)
		res, err := resolver.Resolve(gwRef, scope, []engine.Overlay{ovLim, ovLim2})
		if err != nil {
			t.Fatalf("expected ordered stacking to succeed, got %v", err)
		}
		limNode := res.Definitions[limRef.String()]
		if limNode.Provenance["/spec/rps"].Overlay != "ov-lim-2@1.0.0" {
			t.Fatalf("expected winning overlay ov-lim-2@1.0.0 on /spec/rps, got %+v", limNode.Provenance["/spec/rps"])
		}
		if limNode.Provenance["/spec/enabled"].Overlay != "ov-lim@1.0.0" {
			t.Fatalf("expected non-overridden /spec/enabled provenance from ov-lim@1.0.0, got %+v", limNode.Provenance["/spec/enabled"])
		}
	})

	t.Run("one valid overlay plus one invalid overlay fails atomically", func(t *testing.T) {
		badLbl := engine.Overlay{
			APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
			Metadata: engine.Metadata{ID: "bad-lbl", Version: "1.0.0"},
			Spec:     engine.OverlaySpec{Target: lblRef, Scope: scope, Changes: json.RawMessage(`{"entries":{"tier":null}}`)},
		}
		if _, err := resolver.Resolve(gwRef, scope, []engine.Overlay{ovLim, badLbl}); !engine.HasCode(err, engine.CodeOverlayDeletionNotAllowed) {
			t.Fatalf("expected %s, got %v", engine.CodeOverlayDeletionNotAllowed, err)
		}
	})
}

func TestDiffGraphsAndDefinitions(t *testing.T) {
	reg, store, gwRef, limRef, lblRef := setupMultiTargetFixture(t)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "pro"}

	baseGraph, err := resolver.Resolve(gwRef, engine.Scope{}, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("identical graphs produce Changed=false and non-nil empty Nodes slice", func(t *testing.T) {
		diff, err := engine.DiffGraphs(baseGraph, baseGraph)
		if err != nil {
			t.Fatalf("DiffGraphs identical failed: %v", err)
		}
		if diff.Changed || diff.Nodes == nil || len(diff.Nodes) != 0 {
			t.Fatalf("expected Changed=false and empty non-nil Nodes, got %+v", diff)
		}
		b, err := json.Marshal(diff)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte(`"nodes":[]`)) {
			t.Fatalf("expected JSON nodes:[] (not null), got %s", b)
		}
	})

	t.Run("base vs multi-target overlay diff preserves false, 0, empty string, and provenance", func(t *testing.T) {
		ovLim := engine.Overlay{
			APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
			Metadata: engine.Metadata{ID: "ov-lim", Version: "1.0.0"},
			Spec:     engine.OverlaySpec{Target: limRef, Scope: scope, Changes: json.RawMessage(`{"rps":0,"enabled":false,"tag":""}`)},
		}
		ovLbl := engine.Overlay{
			APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
			Metadata: engine.Metadata{ID: "ov-lbl", Version: "1.0.0"},
			Spec:     engine.OverlaySpec{Target: lblRef, Scope: scope, Changes: json.RawMessage(`{"entries":{"tier":"pro","region":"us"}}`)},
		}
		proGraph, err := resolver.Resolve(gwRef, scope, []engine.Overlay{ovLim, ovLbl})
		if err != nil {
			t.Fatal(err)
		}

		diff, err := engine.DiffGraphs(baseGraph, proGraph)
		if err != nil {
			t.Fatalf("DiffGraphs failed: %v", err)
		}
		if !diff.Changed || len(diff.Nodes) != 2 {
			t.Fatalf("expected 2 modified nodes, got %+v", diff)
		}
		if diff.Nodes[0].Key != lblRef.String() || diff.Nodes[1].Key != limRef.String() {
			t.Fatalf("expected sorted node keys [labels, limit], got %+v", diff.Nodes)
		}

		// Verify false, 0, and "" serialize under "after" in JSON (not dropped by omitempty)
		b, err := json.Marshal(diff)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"after":false`, `"after":0`, `"after":""`} {
			if !bytes.Contains(b, []byte(want)) {
				t.Fatalf("expected %s in serialized GraphDiff JSON, got:\n%s", want, b)
			}
		}

		// Verify added field (/spec/entries/region) and modified field (/spec/entries/tier) provenance
		lblChanges := diff.Nodes[0].FieldChanges
		if len(lblChanges) != 2 {
			t.Fatalf("expected 2 field changes on labels, got %+v", lblChanges)
		}
		if lblChanges[0].Path != "/spec/entries/region" || lblChanges[0].Op != engine.DiffOpAdded || lblChanges[0].AfterSource.Source != engine.ProvenanceSourceOverlay {
			t.Fatalf("unexpected added field diff: %+v", lblChanges[0])
		}
		if lblChanges[1].Path != "/spec/entries/tier" || lblChanges[1].Op != engine.DiffOpModified ||
			lblChanges[1].BeforeSource.Source != engine.ProvenanceSourceBase ||
			lblChanges[1].AfterSource.Source != engine.ProvenanceSourceOverlay {
			t.Fatalf("unexpected modified field diff: %+v", lblChanges[1])
		}
	})

	t.Run("added and removed nodes across two versions of a graph", func(t *testing.T) {
		limV2 := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "limit",
			Metadata: engine.Metadata{ID: "std", Version: "2.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"rps":250,"enabled":true,"tag":"v2"}`),
		}
		gwV2 := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "gateway",
			Metadata: engine.Metadata{ID: "edge", Version: "2.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"limit":{"kind":"limit","id":"std","version":"2.0.0"},"labels":{"kind":"labels","id":"base_labels","version":"1.0.0"}}`),
		}
		if _, err := store.Put(limV2); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Put(gwV2); err != nil {
			t.Fatal(err)
		}

		v2Graph, err := resolver.Resolve(gwV2.Ref(), engine.Scope{}, nil)
		if err != nil {
			t.Fatal(err)
		}

		diff, err := engine.DiffGraphs(baseGraph, v2Graph)
		if err != nil {
			t.Fatal(err)
		}
		if !diff.Changed {
			t.Fatal("expected Changed=true across v1->v2 graph")
		}
		opsByKey := make(map[string]string, len(diff.Nodes))
		for _, n := range diff.Nodes {
			opsByKey[n.Key] = n.Op
		}
		if opsByKey[gwRef.String()] != engine.DiffOpRemoved ||
			opsByKey[gwV2.Ref().String()] != engine.DiffOpAdded ||
			opsByKey[limRef.String()] != engine.DiffOpRemoved ||
			opsByKey[limV2.Ref().String()] != engine.DiffOpAdded {
			t.Fatalf("unexpected node ops across v1->v2: %+v", opsByKey)
		}
		if _, hasLabels := opsByKey[lblRef.String()]; hasLabels {
			t.Fatalf("unchanged shared dependency labels should not appear in diff")
		}
	})

	t.Run("DiffDefinitions numeric equality and nested removal", func(t *testing.T) {
		d1 := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "k",
			Metadata: engine.Metadata{ID: "d", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"n":1,"nested":{"keep":"a","drop":"b"}}`),
		}
		d2 := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "k",
			Metadata: engine.Metadata{ID: "d", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"n":1.0,"nested":{"keep":"a"}}`),
		}
		changes, err := engine.DiffDefinitions(d1, d2)
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 1 || changes[0].Path != "/spec/nested/drop" || changes[0].Op != engine.DiffOpRemoved {
			t.Fatalf("expected only /spec/nested/drop removal (with 1 == 1.0), got %+v", changes)
		}
	})

	t.Run("DiffGraphs tracks stacked overlay removal and provenance", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		k := engine.Kind{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "cfg", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema: json.RawMessage(`{
					"type": "object",
					"required": ["labels"],
					"properties": {
						"labels": {"type": "object", "additionalProperties": {"type": "string"}}
					}
				}`),
				Overrides: []engine.OverrideRule{
					{Path: "/labels", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true, AllowRemove: true},
				},
			},
		}
		if err := reg.Register(k); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)
		def := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "cfg",
			Metadata: engine.Metadata{ID: "app", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"labels":{"keep":"a","drop":"b"}}`),
		}
		if _, err := store.Put(def); err != nil {
			t.Fatal(err)
		}
		res := engine.NewResolver(reg, store)
		gBase, err := res.Resolve(def.Ref(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		scope := engine.Scope{"env": "prod", "region": "eu"}
		gOver, err := res.Resolve(def.Ref(), scope, []engine.Overlay{
			{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov-1", Version: "1.0.0"},
				Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: engine.Scope{"env": "prod"}, Changes: json.RawMessage(`{"labels":{"drop":{"$op":"remove"}}}`)},
			},
			{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov-2", Version: "1.0.0"},
				Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: engine.Scope{"region": "eu"}, Changes: json.RawMessage(`{"labels":{"added":"c"}}`)},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		diff, err := engine.DiffGraphs(gBase, gOver)
		if err != nil {
			t.Fatal(err)
		}
		if !diff.Changed || len(diff.Nodes) != 1 || len(diff.Nodes[0].FieldChanges) != 2 {
			t.Fatalf("expected 1 node with 2 field changes (added+removed), got %+v", diff)
		}
		fc := diff.Nodes[0].FieldChanges
		if fc[0].Path != "/spec/labels/added" || fc[0].Op != engine.DiffOpAdded || fc[0].AfterSource.Overlay != "ov-2@1.0.0" {
			t.Fatalf("unexpected added field diff: %+v", fc[0])
		}
		if fc[1].Path != "/spec/labels/drop" || fc[1].Op != engine.DiffOpRemoved || fc[1].BeforeSource.Source != engine.ProvenanceSourceBase {
			t.Fatalf("unexpected removed field diff: %+v", fc[1])
		}
	})
}
