package engine_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func TestIntraDocMemberOfAndMapKeys(t *testing.T) {
	t.Run("KindRegistry validates @keys and member-of rules", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		badNonTerminalKeys := engine.Kind{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "badkeys", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema: json.RawMessage(`{"type":"object"}`),
				Constraints: []engine.ConstraintRule{
					{Type: engine.ConstraintMemberOf, Path: "/a/@keys/b", TargetPath: "/c/@keys"},
				},
			},
		}
		if err := reg.Register(badNonTerminalKeys); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for non-terminal @keys, got %v", engine.CodeKindInvalid, err)
		}

		badRefPathOnMemberOf := engine.Kind{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "badmember", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema: json.RawMessage(`{"type":"object"}`),
				Constraints: []engine.ConstraintRule{
					{Type: engine.ConstraintMemberOf, Path: "/a/*", RefPath: "/dep", TargetPath: "/c"},
				},
			},
		}
		if err := reg.Register(badRefPathOnMemberOf); !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s for ref_path on member-of, got %v", engine.CodeKindInvalid, err)
		}
	})

	// Lasso status_catalog style: buckets/*/statuses/* in /statuses/@keys AND json-builder displayOrder/* in /fields/*/fieldId
	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "status_catalog", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["statuses", "buckets", "fields", "displayOrder"],
				"properties": {
					"statuses": {
						"type": "object",
						"additionalProperties": {
							"type": "object",
							"required": ["color", "bucket"],
							"properties": {
								"color": {"type": "string"},
								"bucket": {"type": "string"}
							}
						}
					},
					"buckets": {
						"type": "object",
						"additionalProperties": {
							"type": "object",
							"required": ["statuses"],
							"properties": {
								"statuses": {"type": "array", "items": {"type": "string"}}
							}
						}
					},
					"fields": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["fieldId"],
							"properties": {"fieldId": {"type": "string"}}
						}
					},
					"displayOrder": {
						"type": "array",
						"items": {"type": "string"}
					}
				}
			}`),
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintMemberOf, Path: "/buckets/*/statuses/*", TargetPath: "/statuses/@keys"},
				{Type: engine.ConstraintMemberOf, Path: "/statuses/*/bucket", TargetPath: "/buckets/@keys"},
				{Type: engine.ConstraintMemberOf, Path: "/displayOrder/*", TargetPath: "/fields/*/fieldId"},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	good := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "status_catalog",
		Metadata: engine.Metadata{ID: "main", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"statuses": {
				"error": {"color": "red", "bucket": "failed"},
				"completed": {"color": "green", "bucket": "done"}
			},
			"buckets": {
				"failed": {"statuses": ["error"]},
				"done": {"statuses": ["completed"]}
			},
			"fields": [{"fieldId": "f1"}, {"fieldId": "f2"}],
			"displayOrder": ["f2", "f1"]
		}`),
	}
	if _, err := store.Put(good); err != nil {
		t.Fatalf("expected valid intra-doc member-of, got %v", err)
	}

	bad := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "status_catalog",
		Metadata: engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"statuses": {"error": {"color": "red", "bucket": "failed"}},
			"buckets": {"failed": {"statuses": ["error", "ghost_status"]}},
			"fields": [{"fieldId": "f1"}],
			"displayOrder": ["f1", "missing_field"]
		}`),
	}
	if _, err := store.Put(bad); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for missing member-of key/value, got %v", engine.CodeConstraintViolation, err)
	}
}

func TestMapEntryAllowObjectValues(t *testing.T) {
	reg := engine.NewKindRegistry()

	// Rejected on non-map override operation
	badRule := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "bad", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:    json.RawMessage(`{"type":"object","properties":{"n":{"type":"string"}}}`),
			Overrides: []engine.OverrideRule{{Path: "/n", Operation: engine.OpReplaceScalar, AllowObjectValues: true}},
		},
	}
	if err := reg.Register(badRule); !engine.HasCode(err, engine.CodeKindInvalid) {
		t.Fatalf("expected %s for allowObjectValues on replace-scalar, got %v", engine.CodeKindInvalid, err)
	}

	k := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "status_palette", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["statuses", "locked_map"],
				"properties": {
					"statuses": {
						"type": "object",
						"additionalProperties": {
							"type": "object",
							"required": ["color", "priority"],
							"additionalProperties": false,
							"properties": {
								"color": {"type": "string"},
								"priority": {"type": "integer"}
							}
						}
					},
					"locked_map": {
						"type": "object",
						"additionalProperties": true
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/statuses", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true, AllowObjectValues: true, AllowRemove: true},
				{Path: "/locked_map", Operation: engine.OpMapEntryReplace},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "status_palette",
		Metadata: engine.Metadata{ID: "default", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"statuses": {
				"error": {"color": "red", "priority": 1},
				"legacy": {"color": "gray", "priority": 9}
			},
			"locked_map": {"a": "1"}
		}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}

	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"environment": "qa"}

	// Without allowObjectValues, map object entry still rejected cleanly
	if _, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-obj", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"locked_map":{"a":{"nested":true}}}`)},
	}}); !engine.HasCode(err, engine.CodeOverlayTypeMismatch) {
		t.Fatalf("expected %s without allowObjectValues, got %v", engine.CodeOverlayTypeMismatch, err)
	}

	// Whole-object replacement, addition, removal, and inherited leaf provenance
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "qa-colors", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: def.Ref(), Scope: scope,
			Changes: json.RawMessage(`{
				"statuses": {
					"error": {"color": "orange", "priority": 2},
					"canary": {"color": "purple", "priority": 3},
					"legacy": {"$op": "remove"}
				}
			}`),
		},
	}
	res, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{ov})
	if err != nil {
		t.Fatalf("object map entry overlay failed: %v", err)
	}
	rd := res.Definitions[def.Ref().String()]
	if rd.Provenance["/spec/statuses/error/color"].Overlay != "qa-colors@1.0.0" {
		t.Fatalf("expected inherited overlay provenance on /spec/statuses/error/color, got %+v", rd.Provenance["/spec/statuses/error/color"])
	}
	if rd.Provenance["/spec/statuses/canary/priority"].Overlay != "qa-colors@1.0.0" {
		t.Fatalf("expected inherited overlay provenance on /spec/statuses/canary/priority, got %+v", rd.Provenance["/spec/statuses/canary/priority"])
	}

	// Stacking a second overlay that restores exact original object reverts leaves to base provenance
	ovRestore := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "restore-error", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  def.Ref(), Scope: scope,
			Changes: json.RawMessage(`{"statuses":{"error":{"color":"red","priority":1}}}`),
		},
	}
	resRestored, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{ov, ovRestore})
	if err != nil {
		t.Fatalf("restore stacked object resolve failed: %v", err)
	}
	if resRestored.Definitions[def.Ref().String()].Provenance["/spec/statuses/error/color"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected restored object leaf provenance reverted to base, got %+v", resRestored.Definitions[def.Ref().String()].Provenance["/spec/statuses/error/color"])
	}
}

func TestMultiErrorValidation(t *testing.T) {
	reg := engine.NewKindRegistry()
	leafKind := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "leaf_cfg", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{"type":"object","required":["keys"],"properties":{"keys":{"type":"array","items":{"type":"string"}}}}`),
		},
	}
	catalogKind := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "cat_cfg", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["a", "b", "entries", "tags", "allowed_tags"],
				"properties": {
					"a": {"type": "integer", "minimum": 10},
					"b": {"type": "string", "minLength": 5},
					"entries": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["id", "payload"],
							"properties": {
								"id": {"type": "string"},
								"payload": {"type": "string"}
							}
						}
					},
					"tags": {"type": "array", "items": {"type": "string"}},
					"allowed_tags": {"type": "array", "items": {"type": "string"}},
					"ref1": {"type": "object"},
					"ref2": {"type": "object"}
				}
			}`),
			References: []engine.ReferenceRule{
				{Path: "/ref1", TargetKind: "leaf_cfg"},
				{Path: "/ref2", TargetKind: "leaf_cfg"},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/entries/*/id"},
				{Type: engine.ConstraintJSONString, Path: "/entries/*/payload"},
				{Type: engine.ConstraintMemberOf, Path: "/tags/*", TargetPath: "/allowed_tags/*"},
				{Type: engine.ConstraintRefMemberOf, Path: "/tags/*", RefPath: "/ref1", TargetPath: "/keys/*"},
			},
		},
	}
	if err := reg.Register(leafKind); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(catalogKind); err != nil {
		t.Fatal(err)
	}
	_ = reg.RegisterValidator("cat_cfg", "1.0.0", func(artifact string, _ []byte) error {
		return engine.ValidationErrors{
			{Code: engine.CodeConstraintViolation, Artifact: artifact, Path: "/spec/custom1", Message: "custom issue 1"},
			{Code: engine.CodeConstraintViolation, Artifact: artifact, Path: "/spec/custom2", Message: "custom issue 2"},
		}
	})

	// Multi-error single definition validation: 2 schema errors + 1 unique-by + 1 json-string + 1 member-of + 2 custom validators = 7+ errors!
	badDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "cat_cfg",
		Metadata: engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"a": 1,
			"b": "x",
			"entries": [
				{"id": "dup", "payload": "{ok:false"},
				{"id": "dup", "payload": "{}"}
			],
			"tags": ["unknown_tag"],
			"allowed_tags": ["ok_tag"]
		}`),
	}
	_, errs := engine.ValidateDefinitionAll(reg, badDef)
	if len(errs) < 7 {
		t.Fatalf("expected at least 7 multi-errors, got %d: %v", len(errs), engine.ValidationErrors(errs))
	}

	// Verify ValidationErrors satisfies HasCode & errors.As cleanly
	wrapped := engine.ValidationErrors(errs)
	if !engine.HasCode(wrapped, engine.CodeSchemaValidationFailed) || !engine.HasCode(wrapped, engine.CodeConstraintViolation) {
		t.Fatalf("HasCode failed on ValidationErrors: %s", wrapped.Error())
	}
	var singleErr *engine.Error
	if !errors.As(wrapped, &singleErr) {
		t.Fatal("errors.As failed on ValidationErrors")
	}

	// Multi-error graph validation across missing refs + ref-member-of violations
	regGraph := engine.NewKindRegistry()
	if err := regGraph.Register(leafKind); err != nil {
		t.Fatal(err)
	}
	catNoValidator := catalogKind
	catNoValidator.Metadata.ID = "cat_graph"
	if err := regGraph.Register(catNoValidator); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(regGraph)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "leaf_cfg",
		Metadata: engine.Metadata{ID: "l1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"keys":["valid_only"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "cat_graph",
		Metadata: engine.Metadata{ID: "g1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"a": 20,
			"b": "valid_str",
			"entries": [{"id": "e1", "payload": "{}"}],
			"tags": ["valid_only", "missing_in_leaf"],
			"allowed_tags": ["valid_only", "missing_in_leaf"],
			"ref1": {"kind": "leaf_cfg", "id": "l1", "version": "1.0.0"},
			"ref2": {"kind": "leaf_cfg", "id": "does_not_exist", "version": "1.0.0"}
		}`),
	}); err != nil {
		t.Fatal(err)
	}

	graphErrs := engine.ValidateGraphAll(store, regGraph, engine.Reference{Kind: "cat_graph", ID: "g1", Version: "1.0.0"})
	msg := engine.ValidationErrors(graphErrs).Error()
	if len(graphErrs) != 2 || !strings.Contains(msg, engine.CodeRefNotFound) || !strings.Contains(msg, engine.CodeConstraintViolation) {
		t.Fatalf("expected both REF_NOT_FOUND and CONSTRAINT_VIOLATION from ValidateGraphAll, got %d errs: %s", len(graphErrs), msg)
	}
}
