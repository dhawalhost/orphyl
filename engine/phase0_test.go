package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func TestJSONStringConstraint(t *testing.T) {
	t.Run("KindRegistry rejects extraneous fields on json-string constraint", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		badCases := []engine.ConstraintRule{
			{Type: engine.ConstraintJSONString, Path: "/payload", Target: "100"},
			{Type: engine.ConstraintJSONString, Path: "/payload", TargetPath: "/other"},
			{Type: engine.ConstraintJSONString, Path: "/payload", RefPath: "/dep"},
		}
		for i, c := range badCases {
			k := engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: fmt.Sprintf("k%d", i), Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:      json.RawMessage(`{"type":"object","properties":{"payload":{"type":"string"}}}`),
					Constraints: []engine.ConstraintRule{c},
				},
			}
			if err := reg.Register(k); !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("case %d: expected %s, got %v", i, engine.CodeKindInvalid, err)
			}
		}
	})

	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "webhook_template", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["header_json", "records"],
				"properties": {
					"header_json": {"type": "string"},
					"records": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["id", "payload"],
							"properties": {
								"id": {"type": "string"},
								"payload": {"type": "string"}
							}
						}
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/header_json", Operation: engine.OpReplaceScalar},
				{Path: "/records", Operation: engine.OpArrayEntryUpsert, KeyField: "id"},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintJSONString, Path: "/header_json"},
				{Type: engine.ConstraintJSONString, Path: "/records/*/payload"},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	good := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "webhook_template",
		Metadata: engine.Metadata{ID: "tpl1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"header_json": "{\"version\":1}",
			"records": [
				{"id": "r1", "payload": "[1,2,3]"},
				{"id": "r2", "payload": "true"}
			]
		}`),
	}
	if _, err := store.Put(good); err != nil {
		t.Fatalf("expected valid json-string definition, got %v", err)
	}

	badScalar := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "webhook_template",
		Metadata: engine.Metadata{ID: "bad1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"header_json": "{not-json",
			"records": [{"id": "r1", "payload": "{}"}]
		}`),
	}
	if _, err := store.Put(badScalar); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for invalid header_json, got %v", engine.CodeConstraintViolation, err)
	}

	badWildcard := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "webhook_template",
		Metadata: engine.Metadata{ID: "bad2", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"header_json": "{}",
			"records": [
				{"id": "r1", "payload": "{}"},
				{"id": "r2", "payload": "broken:"}
			]
		}`),
	}
	if _, err := store.Put(badWildcard); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for invalid wildcard payload, got %v", engine.CodeConstraintViolation, err)
	}

	// Schema allows non-string or wildcard catches non-string when unvalidated by schema
	regAny := engine.NewKindRegistry()
	if err := regAny.Register(engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "loose", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:      json.RawMessage(`{"type":"object","properties":{"payload":{}}}`),
			Constraints: []engine.ConstraintRule{{Type: engine.ConstraintJSONString, Path: "/payload"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	storeAny := engine.NewDefinitionStore(regAny)
	if _, err := storeAny.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "loose",
		Metadata: engine.Metadata{ID: "num", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"payload": 123}`),
	}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for non-string json-string target, got %v", engine.CodeConstraintViolation, err)
	}

	// Post-overlay invalid json-string is rejected atomically
	res := engine.NewResolver(reg, store)
	scope := engine.Scope{"env": "prod"}
	if _, err := res.Resolve(good.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "ov-bad", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: good.Ref(), Scope: scope, Changes: json.RawMessage(`{"header_json":"[unclosed"}`)},
	}}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s post-overlay, got %v", engine.CodeConstraintViolation, err)
	}
}

func TestCustomSpecValidators(t *testing.T) {
	reg := engine.NewKindRegistry()

	if err := reg.RegisterValidator("missing", "1.0.0", func(string, []byte) error { return nil }); !engine.HasCode(err, engine.CodeKindNotFound) {
		t.Fatalf("expected %s for missing kind, got %v", engine.CodeKindNotFound, err)
	}

	k := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "release_window", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["start", "end", "status"],
				"properties": {
					"start": {"type": "integer"},
					"end": {"type": "integer"},
					"status": {"type": "string", "enum": ["draft", "ready"]},
					"notes": {"type": "string"}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/end", Operation: engine.OpReplaceScalar},
				{Path: "/status", Operation: engine.OpReplaceScalar},
				{Path: "/notes", Operation: engine.OpReplaceScalar},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterValidator("release_window", "1.0.0", nil); !engine.HasCode(err, engine.CodeKindInvalid) {
		t.Fatalf("expected %s for nil validator, got %v", engine.CodeKindInvalid, err)
	}

	var callOrder []string
	if err := reg.RegisterValidator("release_window", "1.0.0", func(artifact string, specJSON []byte) error {
		callOrder = append(callOrder, "v1")
		var spec struct {
			Start int `json:"start"`
			End   int `json:"end"`
		}
		if err := json.Unmarshal(specJSON, &spec); err != nil {
			return err
		}
		if spec.Start >= spec.End {
			return &engine.Error{
				Code:     engine.CodeConstraintViolation,
				Artifact: artifact,
				Path:     "/spec/end",
				Message:  "end must be greater than start",
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterValidator("release_window", "1.0.0", func(_ string, specJSON []byte) error {
		callOrder = append(callOrder, "v2")
		var spec struct {
			Status string `json:"status"`
			Notes  string `json:"notes"`
		}
		if err := json.Unmarshal(specJSON, &spec); err != nil {
			return err
		}
		if spec.Status == "ready" && strings.TrimSpace(spec.Notes) == "" {
			return errors.New("ready window requires non-empty notes")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// ValidateDefinition succeeds and runs validators in registration order
	validDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "release_window",
		Metadata: engine.Metadata{ID: "win1", Version: "1", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"start": 10, "end": 20, "status": "draft", "notes": ""}`),
	}
	snap, err := engine.ValidateDefinition(reg, validDef)
	if err != nil {
		t.Fatalf("expected ValidateDefinition to succeed, got %v", err)
	}
	if snap.KindVersion != "1.0.0" || snap.ContentHash == "" {
		t.Fatalf("unexpected validated snapshot: %+v", snap)
	}
	if strings.Join(callOrder, ",") != "v1,v2" {
		t.Fatalf("expected validator order v1,v2, got %v", callOrder)
	}

	// Plain error is wrapped as CodeConstraintViolation at /spec
	store := engine.NewDefinitionStore(reg)
	if _, err := store.Put(validDef); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "release_window",
		Metadata: engine.Metadata{ID: "bad-ready", Version: "1", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"start": 10, "end": 20, "status": "ready", "notes": ""}`),
	}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for plain validator error, got %v", engine.CodeConstraintViolation, err)
	}

	// Custom *engine.Error path preserved verbatim, and Resolver runs ValidateSpec post-overlay
	res := engine.NewResolver(reg, store)
	scope := engine.Scope{"env": "prod"}
	_, err = res.Resolve(validDef.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-end", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: validDef.Ref(), Scope: scope, Changes: json.RawMessage(`{"end": 5}`)},
	}})
	var engErr *engine.Error
	if !errors.As(err, &engErr) || engErr.Code != engine.CodeConstraintViolation || engErr.Path != "/spec/end" {
		t.Fatalf("expected post-overlay *engine.Error with /spec/end, got %v", err)
	}
}

type lazyMockDBReader struct {
	mu       sync.Mutex
	snaps    map[string]engine.Snapshot
	getCalls map[string]int
}

func (m *lazyMockDBReader) Get(ref engine.Reference) (engine.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getCalls == nil {
		m.getCalls = make(map[string]int)
	}
	key := ref.String()
	m.getCalls[key]++
	s, ok := m.snaps[key]
	if !ok {
		return engine.Snapshot{}, &engine.Error{Code: engine.CodeDefNotFound, Artifact: key, Message: "not found"}
	}
	cp := s
	cp.Definition.Spec = append([]byte(nil), s.Definition.Spec...)
	return cp, nil
}

func (m *lazyMockDBReader) HasLogicalID(kind, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.snaps {
		if s.Definition.Kind == kind && s.Definition.Metadata.ID == id {
			return true
		}
	}
	return false
}

func TestSnapshotReaderAndCachedReader(t *testing.T) {
	// Typed nil *DefinitionStore passed as SnapshotReader triggers clean CodeDefInvalid error (no panic).
	var nilStore *engine.DefinitionStore
	if _, err := engine.BuildGraph(nilStore, engine.NewKindRegistry(), engine.Reference{Kind: "k", ID: "id", Version: "1"}); !engine.HasCode(err, engine.CodeDefInvalid) {
		t.Fatalf("expected %s for typed-nil SnapshotReader, got %v", engine.CodeDefInvalid, err)
	}
	if engine.NewCachedReader(nilStore) != nil {
		t.Fatal("expected NewCachedReader(typed-nil) to return nil")
	}

	reg := engine.NewKindRegistry()
	for _, kindDef := range []engine.Kind{
		{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "leaf", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:    json.RawMessage(`{"type":"object","required":["val"],"properties":{"val":{"type":"integer"}}}`),
				Overrides: []engine.OverrideRule{{Path: "/val", Operation: engine.OpReplaceScalar}},
			},
		},
		{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "mid", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema: json.RawMessage(`{"type":"object","required":["leafRef"],"properties":{"leafRef":{"type":"object"}}}`),
				References: []engine.ReferenceRule{
					{Path: "/leafRef", TargetKind: "leaf", Required: true},
				},
			},
		},
		{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "top", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema: json.RawMessage(`{"type":"object","required":["left","right"],"properties":{"left":{"type":"object"},"right":{"type":"object"}}}`),
				References: []engine.ReferenceRule{
					{Path: "/left", TargetKind: "mid", Required: true},
					{Path: "/right", TargetKind: "mid", Required: true},
				},
			},
		},
	} {
		if err := reg.Register(kindDef); err != nil {
			t.Fatal(err)
		}
	}

	// Build snapshots directly with integer revision versions ("42", "7", etc.) via ValidateDefinition
	defs := []engine.Definition{
		{APIVersion: engine.APIVersionV1, Kind: "leaf", Metadata: engine.Metadata{ID: "shared", Version: "42", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"val":10}`)},
		{APIVersion: engine.APIVersionV1, Kind: "mid", Metadata: engine.Metadata{ID: "m1", Version: "7", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"leafRef":{"kind":"leaf","id":"shared","version":"42"}}`)},
		{APIVersion: engine.APIVersionV1, Kind: "mid", Metadata: engine.Metadata{ID: "m2", Version: "8", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"leafRef":{"kind":"leaf","id":"shared","version":"42"}}`)},
		{APIVersion: engine.APIVersionV1, Kind: "top", Metadata: engine.Metadata{ID: "root", Version: "3", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"left":{"kind":"mid","id":"m1","version":"7"},"right":{"kind":"mid","id":"m2","version":"8"}}`)},
		{APIVersion: engine.APIVersionV1, Kind: "leaf", Metadata: engine.Metadata{ID: "unrelated", Version: "99", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"val":999}`)},
	}
	snaps := make(map[string]engine.Snapshot, len(defs))
	for _, d := range defs {
		snap, err := engine.ValidateDefinition(reg, d)
		if err != nil {
			t.Fatal(err)
		}
		snaps[d.Ref().String()] = snap
	}

	db := &lazyMockDBReader{snaps: snaps}
	cached := engine.NewCachedReader(db)

	topRef := engine.Reference{Kind: "top", ID: "root", Version: "3"}
	leafRef := engine.Reference{Kind: "leaf", ID: "shared", Version: "42"}
	res, err := engine.NewResolver(reg, cached).Resolve(topRef, engine.Scope{"env": "prod"}, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "ov-leaf", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: leafRef, Scope: engine.Scope{"env": "prod"}, Changes: json.RawMessage(`{"val":99}`)},
	}})
	if err != nil {
		t.Fatalf("lazy cached resolve failed: %v", err)
	}
	if len(res.Definitions) != 4 {
		t.Fatalf("expected 4 reachable definitions, got %d", len(res.Definitions))
	}
	// Shared diamond leaf must be fetched from DB only once thanks to NewCachedReader, and unrelated must never be fetched!
	if db.getCalls[leafRef.String()] != 1 {
		t.Fatalf("expected 1 DB Get call for shared diamond leaf, got %d", db.getCalls[leafRef.String()])
	}
	if db.getCalls["leaf/unrelated@99"] != 0 {
		t.Fatalf("expected 0 DB Get calls for unrelated record, got %d", db.getCalls["leaf/unrelated@99"])
	}

	// HasLogicalID via SnapshotReader distinguishes REF_WRONG_VERSION cleanly
	badVer := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "mid",
		Metadata: engine.Metadata{ID: "badver", Version: "1", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"leafRef":{"kind":"leaf","id":"shared","version":"999"}}`),
	}
	badSnap, err := engine.ValidateDefinition(reg, badVer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.ValidateReferences(cached, reg, badSnap); !engine.HasCode(err, engine.CodeRefWrongVersion) {
		t.Fatalf("expected %s, got %v", engine.CodeRefWrongVersion, err)
	}
}

func TestHostVersionPinningAndOverlayBinding(t *testing.T) {
	reg := engine.NewKindRegistry()
	sectionKind := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "section", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:    json.RawMessage(`{"type":"object","required":["title"],"properties":{"title":{"type":"string"}}}`),
			Overrides: []engine.OverrideRule{{Path: "/title", Operation: engine.OpReplaceScalar}},
		},
	}
	modelKind := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "model", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["primary", "sections"],
				"properties": {
					"primary": {"type": "object"},
					"sections": {"type": "array", "items": {"type": "object"}}
				}
			}`),
			References: []engine.ReferenceRule{
				{Path: "/primary", TargetKind: "section", Required: true},
				{Path: "/sections/*", TargetKind: "section", Required: true},
			},
		},
	}
	if err := reg.Register(sectionKind); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(modelKind); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	for _, d := range []engine.Definition{
		{APIVersion: engine.APIVersionV1, Kind: "section", Metadata: engine.Metadata{ID: "sec_a", Version: "5", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"title":"Section A"}`)},
		{APIVersion: engine.APIVersionV1, Kind: "section", Metadata: engine.Metadata{ID: "sec_b", Version: "1", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"title":"Section B v1"}`)},
		{APIVersion: engine.APIVersionV1, Kind: "section", Metadata: engine.Metadata{ID: "sec_b", Version: "9", KindVersion: "1.0.0"}, Spec: json.RawMessage(`{"title":"Section B v9"}`)},
	} {
		if _, err := store.Put(d); err != nil {
			t.Fatal(err)
		}
	}

	activeVersions := map[string]string{
		"section/sec_a": "5",
		"section/sec_b": "9",
	}
	resolveActive := func(kind, id string) (string, error) {
		v, ok := activeVersions[kind+"/"+id]
		if !ok {
			return "", fmt.Errorf("missing active version for %s/%s", kind, id)
		}
		return v, nil
	}

	unpinnedModel := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "model",
		Metadata: engine.Metadata{ID: "sample_model", Version: "1", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"primary": {"kind": "section", "id": "sec_a"},
			"sections": [
				{"kind": "section", "id": "sec_b", "version": ""},
				{"kind": "section", "id": "sec_b", "version": "1"}
			]
		}`),
	}
	pinnedModel, err := engine.PinDefinitionReferences(reg, unpinnedModel, resolveActive)
	if err != nil {
		t.Fatalf("PinDefinitionReferences failed: %v", err)
	}
	// Input must not be mutated
	if strings.Contains(string(unpinnedModel.Spec), `"version":"5"`) {
		t.Fatal("PinDefinitionReferences mutated caller Definition.Spec")
	}
	if _, err := store.Put(pinnedModel); err != nil {
		t.Fatalf("putting pinned model failed: %v", err)
	}

	// Bind unpinned overlay target + already-pinned overlay via BindOverlayTargets
	ovUnpinned := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "ov-sec-b", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "section", ID: "sec_b"},
			Scope:   engine.Scope{"client": "c1"},
			Changes: json.RawMessage(`{"title":"Custom Section B"}`),
		},
	}
	bound, err := engine.BindOverlayTargets([]engine.Overlay{ovUnpinned}, resolveActive)
	if err != nil {
		t.Fatalf("BindOverlayTargets failed: %v", err)
	}
	if bound[0].Spec.Target.Version != "9" {
		t.Fatalf("expected bound target version 9, got %q", bound[0].Spec.Target.Version)
	}

	res, err := engine.NewResolver(reg, store).Resolve(pinnedModel.Ref(), engine.Scope{"client": "c1"}, bound)
	if err != nil {
		t.Fatalf("Resolve with pinned refs and bound overlay failed: %v", err)
	}
	// Verify sec_b@9 got overlaid while sec_b@1 (already explicitly pinned) stayed untouched!
	if !strings.Contains(string(res.Definitions["section/sec_b@9"].Definition.Spec), "Custom Section B") {
		t.Fatalf("expected sec_b@9 to receive overlay, got %s", res.Definitions["section/sec_b@9"].Definition.Spec)
	}
	if !strings.Contains(string(res.Definitions["section/sec_b@1"].Definition.Spec), "Section B v1") {
		t.Fatalf("expected pre-pinned sec_b@1 to remain untouched, got %s", res.Definitions["section/sec_b@1"].Definition.Spec)
	}

	// Reject "latest" in PinDefinitionReferences and BindOverlayTarget
	latestDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "model",
		Metadata: engine.Metadata{ID: "bad", Version: "1", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"primary":{"kind":"section","id":"sec_a","version":"latest"},"sections":[{"kind":"section","id":"sec_b","version":"1"}]}`),
	}
	if _, err := engine.PinDefinitionReferences(reg, latestDef, resolveActive); !engine.HasCode(err, engine.CodeRefInvalidVersion) {
		t.Fatalf("expected %s for latest version in PinDefinitionReferences, got %v", engine.CodeRefInvalidVersion, err)
	}
	if _, err := engine.BindOverlayTarget(ovUnpinned, "latest"); !engine.HasCode(err, engine.CodeRefInvalidVersion) {
		t.Fatalf("expected %s for latest target in BindOverlayTarget, got %v", engine.CodeRefInvalidVersion, err)
	}
}
