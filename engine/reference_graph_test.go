package engine_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func setupNodeKind(t *testing.T, reg *engine.KindRegistry) {
	t.Helper()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "node", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"next": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": {"type": "string"},
							"id": {"type": "string"},
							"version": {"type": "string"}
						}
					},
					"deps": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["kind", "id", "version"],
							"properties": {
								"kind": {"type": "string"},
								"id": {"type": "string"},
								"version": {"type": "string"}
							}
						}
					}
				}
			}`),
			References: []engine.ReferenceRule{
				{Path: "/next", TargetKind: "node"},
				{Path: "/deps/*", TargetKind: "node"},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatalf("register node kind: %v", err)
	}
	other := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "leaf", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{"type":"object"}`),
		},
	}
	if err := reg.Register(other); err != nil {
		t.Fatalf("register leaf kind: %v", err)
	}
}

func putNode(t *testing.T, store *engine.DefinitionStore, id, version, specJSON string) engine.Reference {
	t.Helper()
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "node",
		Metadata:   engine.Metadata{ID: id, Version: version, KindVersion: "1.0.0"},
		Spec:       json.RawMessage(specJSON),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatalf("put node %s@%s: %v", id, version, err)
	}
	return def.Ref()
}

func TestTypedReferences(t *testing.T) {
	reg := engine.NewKindRegistry()
	setupNodeKind(t, reg)
	store := engine.NewDefinitionStore(reg)

	putNode(t, store, "target", "1.0.0", `{}`)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "leaf",
		Metadata:   engine.Metadata{ID: "wrong_kind_target", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("valid reference", func(t *testing.T) {
		root := putNode(t, store, "valid_src", "1.0.0", `{"next":{"kind":"node","id":"target","version":"1.0.0"}}`)
		g, err := engine.BuildGraph(store, reg, root)
		if err != nil {
			t.Fatalf("expected valid graph, got %v", err)
		}
		if len(g.Dependencies) != 1 || g.Dependencies[0].ID != "target" {
			t.Fatalf("unexpected dependencies: %+v", g.Dependencies)
		}
	})

	t.Run("missing target", func(t *testing.T) {
		root := putNode(t, store, "missing_src", "1.0.0", `{"next":{"kind":"node","id":"missing","version":"1.0.0"}}`)
		_, err := engine.BuildGraph(store, reg, root)
		if !engine.HasCode(err, engine.CodeRefNotFound) {
			t.Fatalf("expected %s, got %v", engine.CodeRefNotFound, err)
		}
	})

	t.Run("wrong version", func(t *testing.T) {
		root := putNode(t, store, "wrong_ver_src", "1.0.0", `{"next":{"kind":"node","id":"target","version":"2.0.0"}}`)
		_, err := engine.BuildGraph(store, reg, root)
		if !engine.HasCode(err, engine.CodeRefWrongVersion) {
			t.Fatalf("expected %s, got %v", engine.CodeRefWrongVersion, err)
		}
	})

	t.Run("wrong kind", func(t *testing.T) {
		root := putNode(t, store, "wrong_kind_src", "1.0.0", `{"next":{"kind":"leaf","id":"wrong_kind_target","version":"1.0.0"}}`)
		_, err := engine.BuildGraph(store, reg, root)
		if !engine.HasCode(err, engine.CodeRefWrongKind) {
			t.Fatalf("expected %s, got %v", engine.CodeRefWrongKind, err)
		}
	})

	t.Run("latest ref rejected", func(t *testing.T) {
		root := putNode(t, store, "latest_src", "1.0.0", `{"next":{"kind":"node","id":"target","version":"latest"}}`)
		_, err := engine.BuildGraph(store, reg, root)
		if !engine.HasCode(err, engine.CodeRefInvalidVersion) {
			t.Fatalf("expected %s, got %v", engine.CodeRefInvalidVersion, err)
		}
	})
}

func TestGraphCyclesAndDeterminism(t *testing.T) {
	t.Run("self cycle rejected", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		setupNodeKind(t, reg)
		store := engine.NewDefinitionStore(reg)

		a := putNode(t, store, "a", "1.0.0", `{"next":{"kind":"node","id":"a","version":"1.0.0"}}`)
		_, err := engine.BuildGraph(store, reg, a)
		if !engine.HasCode(err, engine.CodeGraphCycle) {
			t.Fatalf("expected %s, got %v", engine.CodeGraphCycle, err)
		}
	})

	t.Run("three-node cycle rejected", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		setupNodeKind(t, reg)
		store := engine.NewDefinitionStore(reg)

		a := putNode(t, store, "a", "1.0.0", `{"next":{"kind":"node","id":"b","version":"1.0.0"}}`)
		putNode(t, store, "b", "1.0.0", `{"next":{"kind":"node","id":"c","version":"1.0.0"}}`)
		putNode(t, store, "c", "1.0.0", `{"next":{"kind":"node","id":"a","version":"1.0.0"}}`)

		_, err := engine.BuildGraph(store, reg, a)
		if !engine.HasCode(err, engine.CodeGraphCycle) {
			t.Fatalf("expected %s, got %v", engine.CodeGraphCycle, err)
		}
	})

	t.Run("diamond DAG succeeds and dependency order is deterministic", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		setupNodeKind(t, reg)
		store := engine.NewDefinitionStore(reg)

		putNode(t, store, "shared", "1.0.0", `{}`)
		putNode(t, store, "left", "1.0.0", `{"next":{"kind":"node","id":"shared","version":"1.0.0"}}`)
		putNode(t, store, "right", "1.0.0", `{"next":{"kind":"node","id":"shared","version":"1.0.0"}}`)
		root := putNode(t, store, "top", "1.0.0", `{
			"deps": [
				{"kind":"node","id":"left","version":"1.0.0"},
				{"kind":"node","id":"right","version":"1.0.0"}
			]
		}`)

		var baseline []engine.Reference
		for i := 0; i < 50; i++ {
			g, err := engine.BuildGraph(store, reg, root)
			if err != nil {
				t.Fatalf("run %d failed: %v", i, err)
			}
			if i == 0 {
				baseline = g.Dependencies
				if len(baseline) != 3 || baseline[0].ID != "shared" {
					t.Fatalf("expected topological order starting with shared, got %+v", baseline)
				}
			} else {
				if len(g.Dependencies) != len(baseline) {
					t.Fatalf("non-deterministic length")
				}
				for j := range baseline {
					if g.Dependencies[j] != baseline[j] {
						t.Fatalf("non-deterministic order at run %d: got %+v want %+v", i, g.Dependencies, baseline)
					}
				}
			}
		}
	})
}
