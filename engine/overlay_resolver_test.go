package engine_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func setupStatusMappingFixture(t *testing.T) (*engine.KindRegistry, *engine.DefinitionStore, engine.Reference) {
	t.Helper()
	reg := engine.NewKindRegistry()
	if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "status_mapping",
		Metadata:   engine.Metadata{ID: "delivery_status", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"status_type": "delivery",
			"mapping": {
				"PENDING": "pending",
				"COMPLETE": "completed"
			}
		}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	return reg, store, def.Ref()
}

func TestOverlayRestrictions(t *testing.T) {
	reg, store, root := setupStatusMappingFixture(t)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "acme"}

	cases := []struct {
		name     string
		overlay  engine.Overlay
		wantCode string
	}{
		{
			name: "prohibited path",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov1", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"status_type":"hacked"}`),
				},
			},
			wantCode: engine.CodeOverlayPathNotAllowed,
		},
		{
			name: "wrong target",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov2", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  engine.Reference{Kind: "status_mapping", ID: "other", Version: "1.0.0"},
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"X":"y"}}`),
				},
			},
			wantCode: engine.CodeOverlayTargetMismatch,
		},
		{
			name: "wrong tenant scope",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov3", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   engine.Scope{"tenant": "other_tenant"},
					Changes: json.RawMessage(`{"mapping":{"X":"y"}}`),
				},
			},
			wantCode: engine.CodeOverlayScopeMismatch,
		},
		{
			name: "deletion via null rejected",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov4", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"PENDING":null}}`),
				},
			},
			wantCode: engine.CodeOverlayDeletionNotAllowed,
		},
		{
			name: "array value rejected",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov5", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"PENDING":["a"]}}`),
				},
			},
			wantCode: engine.CodeOverlayArrayNotAllowed,
		},
		{
			name: "invalid final schema value rejected atomically",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov6", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"READY":"processing","BAD":123}}`),
				},
			},
			wantCode: engine.CodeSchemaValidationFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.Resolve(root, scope, []engine.Overlay{tc.overlay})
			if !engine.HasCode(err, tc.wantCode) {
				t.Fatalf("expected code %s, got %v", tc.wantCode, err)
			}
		})
	}

	t.Run("atomic failure does not mutate base snapshot", func(t *testing.T) {
		snap, err := store.Get(root)
		if err != nil {
			t.Fatal(err)
		}
		var specMap map[string]any
		if err := json.Unmarshal(snap.Definition.Spec, &specMap); err != nil {
			t.Fatal(err)
		}
		m := specMap["mapping"].(map[string]any)
		if _, exists := m["READY"]; exists {
			t.Fatal("failed overlay mutated base snapshot")
		}
	})

	t.Run("duplicate overlay instance rejected", func(t *testing.T) {
		ov := engine.Overlay{
			APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
			Metadata: engine.Metadata{ID: "ov1", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  root,
				Scope:   scope,
				Changes: json.RawMessage(`{"mapping":{"READY":"processing"}}`),
			},
		}
		_, err := resolver.Resolve(root, scope, []engine.Overlay{ov, ov})
		if !engine.HasCode(err, engine.CodeOverlayDuplicate) {
			t.Fatalf("expected %s, got %v", engine.CodeOverlayDuplicate, err)
		}
	})
}

func TestReplaceScalarAndMapReplaceOnly(t *testing.T) {
	reg := engine.NewKindRegistry()
	minVal := 1.0
	maxVal := 10.0
	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["retries", "labels"],
				"properties": {
					"retries": {"type": "integer"},
					"labels": {"type": "object", "additionalProperties": {"type": "string"}}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/retries", Operation: engine.OpReplaceScalar, Min: &minVal, Max: &maxVal},
				{Path: "/labels", Operation: engine.OpMapEntryReplace, AdditionalProperties: false},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "p1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"retries":3,"labels":{"tier":"standard"}}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "ent"}

	// Exceeding max rejected
	_, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-max", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"retries":20}`)},
	}})
	if !engine.HasCode(err, engine.CodeOverlayConstraintViolation) {
		t.Fatalf("expected %s, got %v", engine.CodeOverlayConstraintViolation, err)
	}

	// Adding new key under map-entry-replace rejected
	_, err = resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-add", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"labels":{"new_key":"x"}}`)},
	}})
	if !engine.HasCode(err, engine.CodeOverlayAddNotAllowed) {
		t.Fatalf("expected %s, got %v", engine.CodeOverlayAddNotAllowed, err)
	}

	// Valid scalar replace + map entry replace
	res, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "good", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"retries":5,"labels":{"tier":"premium"}}`)},
	}})
	if err != nil {
		t.Fatalf("expected valid resolve, got %v", err)
	}
	rd := res.Definitions[def.Ref().String()]
	if rd.Provenance["/spec/retries"].Source != engine.ProvenanceSourceOverlay || rd.Provenance["/spec/labels/tier"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance, got %+v", rd.Provenance)
	}
}

func TestNoOpOverrideAndRFC6901EscapingAndDeterminism(t *testing.T) {
	reg, store, root := setupStatusMappingFixture(t)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "acme"}

	// COMPLETE is already "completed" (no-op); A/B~C tests RFC 6901 pointer escaping.
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "acme-ov", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: root,
			Scope:  scope,
			Changes: json.RawMessage(`{
				"mapping": {
					"COMPLETE": "completed",
					"A/B~C": "processing"
				}
			}`),
		},
	}

	var baseline []byte
	for i := 0; i < 50; i++ {
		res, err := resolver.Resolve(root, scope, []engine.Overlay{ov})
		if err != nil {
			t.Fatalf("resolve %d failed: %v", i, err)
		}
		b, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			baseline = b
			prov := res.Definitions[root.String()].Provenance
			if prov["/spec/mapping/COMPLETE"].Source != engine.ProvenanceSourceBase {
				t.Fatalf("expected no-op override COMPLETE to retain base provenance, got %+v", prov["/spec/mapping/COMPLETE"])
			}
			if prov["/spec/mapping/A~1B~0C"].Source != engine.ProvenanceSourceOverlay {
				t.Fatalf("expected escaped RFC 6901 path /spec/mapping/A~1B~0C to have overlay provenance, got %+v", prov)
			}
		} else if !bytes.Equal(baseline, b) {
			t.Fatalf("non-deterministic output at run %d", i)
		}
	}
}

func TestOrderedOverlayStackingAndBaseRestoration(t *testing.T) {
	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "alloc_policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["mode", "weights"],
				"properties": {
					"mode": {"type": "string", "enum": ["balanced", "fast", "strict"]},
					"weights": {
						"type": "object",
						"additionalProperties": {"type": "integer", "minimum": 0, "maximum": 100}
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/mode", Operation: engine.OpReplaceScalar},
				{Path: "/weights", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true, AllowRemove: true},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintSumEquals, Path: "/weights/*", Target: "100"},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "alloc_policy",
		Metadata:   engine.Metadata{ID: "default", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"mode":"balanced","weights":{"primary":70,"secondary":30}}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"environment": "prod", "tenant": "acme"}

	// Layer 1 lowers primary to 40 (sum=70 temporarily invalid on its own) and sets mode=fast.
	ovEnv := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "env-prod", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  def.Ref(),
			Scope:   engine.Scope{"environment": "prod"},
			Changes: json.RawMessage(`{"mode":"fast","weights":{"primary":40}}`),
		},
	}
	// Layer 2 restores mode to "balanced" (must revert provenance to base!) and removes secondary, adds canary=60 -> final sum 40+60=100!
	ovTenant := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "tenant-acme", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  def.Ref(),
			Scope:   engine.Scope{"tenant": "acme"},
			Changes: json.RawMessage(`{"mode":"balanced","weights":{"secondary":{"$op":"remove"},"canary":60}}`),
		},
	}

	res, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{ovEnv, ovTenant})
	if err != nil {
		t.Fatalf("expected valid stacked resolve, got %v", err)
	}
	rd := res.Definitions[def.Ref().String()]
	specObj, err := engine.DecodeJSONObject(rd.Definition.Spec)
	if err != nil {
		t.Fatal(err)
	}
	if specObj["mode"] != "balanced" {
		t.Fatalf("expected restored mode=balanced, got %v", specObj["mode"])
	}
	weights := specObj["weights"].(map[string]any)
	if _, hasSec := weights["secondary"]; hasSec {
		t.Fatalf("expected secondary removed, got %v", weights)
	}
	if string(weights["primary"].(json.Number)) != "40" || string(weights["canary"].(json.Number)) != "60" {
		t.Fatalf("unexpected final weights: %v", weights)
	}
	if rd.Provenance["/spec/mode"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected mode provenance reverted to base, got %+v", rd.Provenance["/spec/mode"])
	}
	if rd.Provenance["/spec/weights/primary"].Overlay != "env-prod@1.0.0" {
		t.Fatalf("expected primary provenance from env-prod@1.0.0, got %+v", rd.Provenance["/spec/weights/primary"])
	}
	if rd.Provenance["/spec/weights/canary"].Overlay != "tenant-acme@1.0.0" {
		t.Fatalf("expected canary provenance from tenant-acme@1.0.0, got %+v", rd.Provenance["/spec/weights/canary"])
	}

	// Ordering matters: if final state violates sum-equals, atomic resolve fails.
	ovBadSum := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-sum", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  def.Ref(),
			Scope:   engine.Scope{"tenant": "acme"},
			Changes: json.RawMessage(`{"weights":{"primary":50}}`),
		},
	}
	if _, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{ovEnv, ovTenant, ovBadSum}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s on bad final stacked sum, got %v", engine.CodeConstraintViolation, err)
	}
}

func TestExplicitRemovalRules(t *testing.T) {
	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "svc", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["requiredScalar", "labels", "lockedMap"],
				"properties": {
					"requiredScalar": {"type": "string"},
					"optionalNote": {"type": "string"},
					"lockedScalar": {"type": "string"},
					"labels": {"type": "object", "additionalProperties": {"type": "string"}},
					"lockedMap": {"type": "object", "additionalProperties": {"type": "string"}}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/requiredScalar", Operation: engine.OpReplaceScalar, AllowRemove: true},
				{Path: "/optionalNote", Operation: engine.OpReplaceScalar, AllowRemove: true},
				{Path: "/lockedScalar", Operation: engine.OpReplaceScalar, AllowRemove: false},
				{Path: "/labels", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true, AllowRemove: true},
				{Path: "/lockedMap", Operation: engine.OpMapEntryReplace, AllowRemove: false},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "svc",
		Metadata: engine.Metadata{ID: "api", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"requiredScalar":"ok","optionalNote":"drop me","lockedScalar":"keep","labels":{"a":"1","b":"2"},"lockedMap":{"x":"1"}}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"env": "dev"}

	res, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "rm-valid", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"optionalNote":{"$op":"remove"},"labels":{"b":{"$op":"remove"}}}`)},
	}})
	if err != nil {
		t.Fatalf("expected valid removal, got %v", err)
	}
	specObj, _ := engine.DecodeJSONObject(res.Definitions[def.Ref().String()].Definition.Spec)
	if _, exists := specObj["optionalNote"]; exists {
		t.Fatalf("expected optionalNote removed")
	}
	if _, exists := specObj["labels"].(map[string]any)["b"]; exists {
		t.Fatalf("expected labels.b removed")
	}

	errCases := []struct {
		name     string
		changes  string
		wantCode string
	}{
		{name: "allowRemove false on scalar", changes: `{"lockedScalar":{"$op":"remove"}}`, wantCode: engine.CodeOverlayDeletionNotAllowed},
		{name: "allowRemove false on map", changes: `{"lockedMap":{"x":{"$op":"remove"}}}`, wantCode: engine.CodeOverlayDeletionNotAllowed},
		{name: "remove missing map entry", changes: `{"labels":{"missing":{"$op":"remove"}}}`, wantCode: engine.CodeOverlayPathNotAllowed},
		{name: "extra keys on remove directive", changes: `{"optionalNote":{"$op":"remove","extra":1}}`, wantCode: engine.CodeOverlayInvalid},
		{name: "unknown $op directive", changes: `{"optionalNote":{"$op":"merge"}}`, wantCode: engine.CodeOverlayUnsupportedOp},
		{name: "removing schema-required scalar fails schema", changes: `{"requiredScalar":{"$op":"remove"}}`, wantCode: engine.CodeSchemaValidationFailed},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "rm-bad", Version: "1.0.0"},
				Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(tc.changes)},
			}})
			if !engine.HasCode(err, tc.wantCode) {
				t.Fatalf("expected %s, got %v", tc.wantCode, err)
			}
		})
	}
}

func TestKeyedArrayOverrides(t *testing.T) {
	t.Run("KindRegistry validation of keyField rules", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		badMissingKey := engine.Kind{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "k1", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:    json.RawMessage(`{"type":"object","properties":{"items":{"type":"array"}}}`),
				Overrides: []engine.OverrideRule{{Path: "/items", Operation: engine.OpArrayEntryUpsert}},
			},
		}
		if err := reg.Register(badMissingKey); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for missing keyField, got %v", engine.CodeKindInvalid, err)
		}
		badNonArrayKey := engine.Kind{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "k2", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:    json.RawMessage(`{"type":"object","properties":{"m":{"type":"object"}}}`),
				Overrides: []engine.OverrideRule{{Path: "/m", Operation: engine.OpMapEntryReplace, KeyField: "id"}},
			},
		}
		if err := reg.Register(badNonArrayKey); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for keyField on non-array op, got %v", engine.CodeKindInvalid, err)
		}
	})

	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "routing", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["routes", "locked_routes"],
				"properties": {
					"routes": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["id", "target"],
							"additionalProperties": false,
							"properties": {
								"id": {"type": "string"},
								"target": {"type": "string"},
								"weight": {"type": "integer"}
							}
						}
					},
					"locked_routes": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["id", "target"],
							"additionalProperties": false,
							"properties": {
								"id": {"type": "string"},
								"target": {"type": "string"}
							}
						}
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/routes", Operation: engine.OpArrayEntryUpsert, KeyField: "id", AllowRemove: true},
				{Path: "/locked_routes", Operation: engine.OpArrayEntryReplace, KeyField: "id", AllowRemove: false},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "routing",
		Metadata: engine.Metadata{ID: "main", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"routes": [
				{"id": "api", "target": "v1", "weight": 80},
				{"id": "legacy", "target": "v0", "weight": 20}
			],
			"locked_routes": [{"id": "health", "target": "/ok"}]
		}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"region": "eu", "plan": "pro"}

	ov1 := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "eu-base", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: def.Ref(),
			Scope:  engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{
				"routes": [
					{"id": "api", "target": "v2", "weight": 70},
					{"id": "beta", "target": "v3", "weight": 30}
				]
			}`),
		},
	}
	ov2 := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "pro-override", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: def.Ref(),
			Scope:  engine.Scope{"plan": "pro"},
			Changes: json.RawMessage(`{
				"routes": [
					{"id": "legacy", "$op": "remove"},
					{"id": "beta", "target": "v3-pro", "weight": 40}
				]
			}`),
		},
	}

	res, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{ov1, ov2})
	if err != nil {
		t.Fatalf("keyed-array stacked resolve failed: %v", err)
	}
	rd := res.Definitions[def.Ref().String()]
	specObj, _ := engine.DecodeJSONObject(rd.Definition.Spec)
	routes := specObj["routes"].([]any)
	if len(routes) != 2 {
		t.Fatalf("expected 2 routes after remove+upsert, got %v", routes)
	}
	if routes[0].(map[string]any)["target"] != "v2" || routes[1].(map[string]any)["target"] != "v3-pro" {
		t.Fatalf("unexpected merged routes order/values: %v", routes)
	}
	if rd.Provenance["/spec/routes/0"].Overlay != "eu-base@1.0.0" {
		t.Fatalf("expected /spec/routes/0 provenance eu-base@1.0.0, got %+v", rd.Provenance["/spec/routes/0"])
	}
	if rd.Provenance["/spec/routes/1"].Overlay != "pro-override@1.0.0" {
		t.Fatalf("expected /spec/routes/1 provenance pro-override@1.0.0, got %+v", rd.Provenance["/spec/routes/1"])
	}
	if rd.Provenance["/spec/routes"].Overlay != "pro-override@1.0.0" {
		t.Fatalf("expected /spec/routes array provenance pro-override@1.0.0, got %+v", rd.Provenance["/spec/routes"])
	}
	if rd.Provenance["/spec/locked_routes"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected untouched locked_routes to remain base, got %+v", rd.Provenance["/spec/locked_routes"])
	}

	// Restoring base array reverts provenance to base.
	ovRestore := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "restore", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: def.Ref(),
			Scope:  engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{
				"routes": [
					{"id": "api", "target": "v1", "weight": 80},
					{"id": "beta", "$op": "remove"}
				]
			}`),
		},
	}
	restoredRes, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{ov1, ovRestore})
	if err != nil {
		t.Fatalf("restore resolve failed: %v", err)
	}
	if restoredRes.Definitions[def.Ref().String()].Provenance["/spec/routes"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected restored array provenance to revert to base, got %+v", restoredRes.Definitions[def.Ref().String()].Provenance["/spec/routes"])
	}

	// Array error cases: add rejected under array-entry-replace, duplicate key in patch, missing keyField, remove blocked.
	badCases := []struct {
		name     string
		changes  string
		wantCode string
	}{
		{name: "add rejected on array-entry-replace", changes: `{"locked_routes":[{"id":"extra","target":"/x"}]}`, wantCode: engine.CodeOverlayAddNotAllowed},
		{name: "remove rejected when allowRemove false", changes: `{"locked_routes":[{"id":"health","$op":"remove"}]}`, wantCode: engine.CodeOverlayDeletionNotAllowed},
		{name: "duplicate key in single patch", changes: `{"routes":[{"id":"api","target":"a"},{"id":"api","target":"b"}]}`, wantCode: engine.CodeOverlayInvalid},
		{name: "missing keyField in entry", changes: `{"routes":[{"target":"a"}]}`, wantCode: engine.CodeOverlayInvalid},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "arr-bad", Version: "1.0.0"},
				Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(tc.changes)},
			}})
			if !engine.HasCode(err, tc.wantCode) {
				t.Fatalf("expected %s, got %v", tc.wantCode, err)
			}
		})
	}
}
