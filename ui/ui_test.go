package ui_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
	"github.com/dhawalhost/orphyl/ui"
)

func mustJSON(tb testing.TB, v any) json.RawMessage {
	tb.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("marshal json: %v", err)
	}
	return b
}

func makeUIDef(tb testing.TB, kind, id, version string, spec any) engine.Definition {
	tb.Helper()
	return engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       kind,
		Metadata: engine.Metadata{
			ID:          id,
			Version:     version,
			KindVersion: "1.0.0",
		},
		Spec: mustJSON(tb, spec),
	}
}

func resolveUIGraph(
	tb testing.TB,
	reg *engine.KindRegistry,
	defs []engine.Definition,
	root engine.Reference,
	scope engine.Scope,
	overlays []engine.Overlay,
) engine.ResolvedGraph {
	tb.Helper()
	store := engine.NewDefinitionStore(reg)
	for _, d := range defs {
		if _, err := store.Put(d); err != nil {
			tb.Fatalf("save def %s: %v", d.Ref(), err)
		}
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(root, scope, overlays)
	if err != nil {
		tb.Fatalf("resolve %s: %v", root, err)
	}
	return resolved
}

func samplePacklessUIGraph(tb testing.TB, overlays ...engine.Overlay) engine.ResolvedGraph {
	tb.Helper()
	reg := engine.NewKindRegistry()
	if err := ui.RegisterDefaultKinds(reg); err != nil {
		tb.Fatalf("RegisterDefaultKinds: %v", err)
	}
	root := engine.Reference{Kind: ui.DefaultKindID, ID: "profile_form", Version: "1.0.0"}
	defs := []engine.Definition{
		makeUIDef(tb, ui.DefaultParameterKindID, "ui_cfg", "1.0.0", map[string]any{
			"maxLimit": 5000,
			"minAge":   18,
			"roles": []any{
				map[string]any{"value": "viewer", "label": "Viewer"},
				map[string]any{"value": "editor", "label": "Editor"},
				map[string]any{"value": "admin", "label": "Admin", "disabledWhen": "param('/maxLimit') < 10000"},
			},
			"tags": []string{"alpha", "beta", "gamma"},
		}),
		makeUIDef(tb, ui.DefaultKindID, "profile_form", "1.0.0", map[string]any{
			"parameters": map[string]any{
				"kind":    ui.DefaultParameterKindID,
				"id":      "ui_cfg",
				"version": "1.0.0",
			},
			"title":       "User Profile",
			"description": "Manage member profile and permissions",
			"layout":      "form",
			"labels": map[string]string{
				"general": "General Info",
				"billing": "Billing Limits",
				"save":    "Save Profile",
			},
			"sections": []any{
				map[string]any{"id": "billing", "labelKey": "billing", "order": 2, "visibleWhen": "input('/enableBilling') == true"},
				map[string]any{"id": "general", "labelKey": "general", "order": 1},
			},
			"fields": []any{
				map[string]any{"id": "email", "type": "email", "section": "general", "order": 1, "width": "half", "label": "Email", "required": true},
				map[string]any{"id": "age", "type": "integer", "section": "general", "order": 2, "width": "half", "label": "Age", "minParam": "/minAge", "max": 120},
				map[string]any{"id": "role", "type": "select", "section": "general", "order": 3, "width": "third", "label": "Role", "defaultValue": "viewer", "optionsParam": "/roles"},
				map[string]any{"id": "tags", "type": "multiselect", "section": "general", "order": 4, "width": "half", "label": "Tags", "optionsParam": "/tags", "maxLength": 2},
				map[string]any{"id": "accepted", "type": "boolean", "section": "general", "order": 5, "label": "Accept Terms", "required": true, "defaultValue": true},
				map[string]any{"id": "code", "type": "text", "section": "general", "order": 6, "label": "Code", "defaultExpr": "upper(out('/role'))", "pattern": "^[A-Z0-9_]+$", "minLength": 3, "maxLength": 16},
				map[string]any{"id": "limit", "type": "number", "section": "billing", "order": 7, "label": "Limit", "maxParam": "/maxLimit", "defaultValue": 1000, "disabledWhen": "out('/role') == 'viewer'", "readOnlyWhen": "has_input('/locked') && input('/locked') == true", "rules": []any{map[string]any{"id": "warn_high", "expr": "item('') <= 4000", "message": "Limit above 4000", "severity": "warning"}}},
				map[string]any{"id": "summary", "type": "display", "section": "general", "order": 8, "label": "Summary", "valueExpr": "concat(out('/role'), ':', out('/code'))"},
			},
			"actions": []any{
				map[string]any{"id": "save", "kind": "submit", "labelKey": "save", "variant": "primary", "order": 1, "disableWhenInvalid": true},
				map[string]any{"id": "docs", "kind": "link", "label": "Docs", "variant": "ghost", "order": 2, "href": "https://example.com", "visibleWhen": "out('/role') != 'viewer'"},
			},
		}),
	}
	var scope engine.Scope
	if len(overlays) > 0 {
		scope = overlays[0].Spec.Scope
	}
	return resolveUIGraph(tb, reg, defs, root, scope, overlays)
}

func TestUIRegisterDefaultKindsSectionsVisibilityValidationAndActions(t *testing.T) {
	graph := samplePacklessUIGraph(t)

	// 1. Valid evaluation with billing hidden, custom defaultExpr/valueExpr, dynamic disabled option
	res, err := ui.Evaluate(graph, json.RawMessage(`{"email":"alice@example.com","age":25,"role":"editor","tags":["alpha","beta"]}`))
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !res.Valid || len(res.Errors) != 0 {
		t.Fatalf("expected valid result, got valid=%v errors=%+v", res.Valid, res.Errors)
	}
	if len(res.Sections) != 2 || res.Sections[0].ID != "general" || !res.Sections[0].Visible || res.Sections[1].ID != "billing" || res.Sections[1].Visible {
		t.Fatalf("unexpected resolved sections order/visibility: %+v", res.Sections)
	}
	if res.Values["code"] != "EDITOR" || res.Values["summary"] != "editor:EDITOR" {
		t.Fatalf("unexpected calculated field values: %+v", res.Values)
	}
	// admin option must be disabled because maxLimit (5000) < 10000
	var roleField ui.ResolvedField
	var limitField ui.ResolvedField
	for _, f := range res.Fields {
		if f.ID == "role" {
			roleField = f
		}
		if f.ID == "limit" {
			limitField = f
		}
	}
	if len(roleField.Options) != 3 || !roleField.Options[2].Disabled {
		t.Fatalf("expected admin option disabled, got %+v", roleField.Options)
	}
	if limitField.Visible {
		t.Fatalf("expected limit field hidden when billing section is hidden")
	}
	if len(res.Actions) != 2 || res.Actions[0].Label != "Save Profile" || res.Actions[0].Disabled || !res.Actions[1].Visible {
		t.Fatalf("unexpected actions: %+v", res.Actions)
	}

	// 2. Invalid email + non-integer age + disabled option + accepted=false + warning on visible limit
	badRes, err := ui.Evaluate(graph, json.RawMessage(`{
		"enableBilling": true,
		"email": "not-an-email",
		"age": 20.5,
		"role": "admin",
		"tags": ["alpha", "beta", "gamma"],
		"accepted": false,
		"code": "ab!",
		"limit": 4500,
		"locked": true
	}`))
	if err != nil {
		t.Fatalf("bad Evaluate failed: %v", err)
	}
	if badRes.Valid || len(badRes.Errors) < 6 || len(badRes.Warnings) != 1 {
		t.Fatalf("expected >=6 errors and 1 warning, got valid=%v errs=%+v warns=%+v", badRes.Valid, badRes.Errors, badRes.Warnings)
	}
	// save button must be disabled when !valid
	if !badRes.Actions[0].Disabled {
		t.Fatalf("expected save button disabled on invalid form: %+v", badRes.Actions[0])
	}
}

func TestUIValidationErrorsAndCustomFunc(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := ui.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}

	// RegisterFunc errors
	var nilEng *ui.Engine
	if err := nilEng.RegisterFunc("x", func([]any) (any, error) { return nil, nil }); !engine.HasCode(err, ui.CodeUIInvalid) {
		t.Fatalf("expected UI_INVALID on nil engine, got %v", err)
	}
	eng := ui.NewEngine()
	for _, bad := range []string{"", " a", "a/b", "lower"} {
		if err := eng.RegisterFunc(bad, func([]any) (any, error) { return nil, nil }); !engine.HasCode(err, ui.CodeUIInvalid) {
			t.Fatalf("expected UI_INVALID for RegisterFunc(%q), got %v", bad, err)
		}
	}
	if err := eng.RegisterFunc("ok_fn", func(args []any) (any, error) {
		return strings.HasPrefix(fmt.Sprint(args[0]), "VIP-"), nil
	}); err != nil {
		t.Fatal(err)
	}

	// Compile-time validation errors using Direct ResolvedGraph / valid-schema graphs
	schemaCases := []struct {
		name     string
		spec     map[string]any
		wantCode string
	}{
		{
			name: "missing labelKey",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "text", "labelKey": "nope"}},
			},
			wantCode: ui.CodeUILabelNotFound,
		},
		{
			name: "unknown section",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "text", "section": "missing"}},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "min exceeds max",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "number", "min": 100, "max": 10}},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "invalid pattern regex",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "text", "pattern": "[unclosed"}},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "mutually exclusive defaultValue and defaultExpr",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "text", "defaultValue": "a", "defaultExpr": "'b'"}},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "missing param without has_param",
			spec: map[string]any{
				"parameters": map[string]any{"kind": ui.DefaultParameterKindID, "id": "cfg", "version": "1.0.0"},
				"title":      "T",
				"fields":     []any{map[string]any{"id": "f", "type": "text", "visibleWhen": "param('/missing') == true"}},
			},
			wantCode: ui.CodeUIParamNotFound,
		},
		{
			name: "valueExpr with defaultValue",
			spec: map[string]any{
				"title": "T",
				"fields": []any{
					map[string]any{"id": "f", "type": "text", "valueExpr": "'x'", "defaultValue": "y"},
				},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "valueExpr with defaultExpr",
			spec: map[string]any{
				"title": "T",
				"fields": []any{
					map[string]any{"id": "f", "type": "text", "valueExpr": "'x'", "defaultExpr": "'y'"},
				},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "link action missing href",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "text"}},
				"actions": []any{
					map[string]any{"id": "docs", "kind": "link", "label": "Docs"},
				},
			},
			wantCode: ui.CodeUIInvalid,
		},
		{
			name: "link action unsafe href",
			spec: map[string]any{
				"title":  "T",
				"fields": []any{map[string]any{"id": "f", "type": "text"}},
				"actions": []any{
					map[string]any{"id": "docs", "kind": "link", "label": "Docs", "href": "javascript:alert(1)"},
				},
			},
			wantCode: ui.CodeUIInvalid,
		},
	}

	for _, tc := range schemaCases {
		t.Run(tc.name, func(t *testing.T) {
			root := engine.Reference{Kind: ui.DefaultKindID, ID: "bad_ui", Version: "1.0.0"}
			graph := resolveUIGraph(t, reg, []engine.Definition{
				makeUIDef(t, ui.DefaultParameterKindID, "cfg", "1.0.0", map[string]any{"ok": true}),
				makeUIDef(t, ui.DefaultKindID, "bad_ui", "1.0.0", tc.spec),
			}, root, nil, nil)
			if err := ui.Validate(graph); !engine.HasCode(err, tc.wantCode) {
				t.Fatalf("expected %s, got %v", tc.wantCode, err)
			}
		})
	}

	// Custom func + has_param optional guard propagated from section visibleWhen into child field
	customRoot := engine.Reference{Kind: ui.DefaultKindID, ID: "custom_ui", Version: "1.0.0"}
	customGraph := resolveUIGraph(t, reg, []engine.Definition{
		makeUIDef(t, ui.DefaultParameterKindID, "cfg", "1.0.0", map[string]any{"ok": true}),
		makeUIDef(t, ui.DefaultKindID, "custom_ui", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": ui.DefaultParameterKindID, "id": "cfg", "version": "1.0.0"},
			"title":      "VIP Form",
			"sections":   []any{map[string]any{"id": "vip", "title": "VIP", "visibleWhen": "has_param('/vipEnabled') && param('/vipEnabled') == true"}},
			"fields": []any{
				map[string]any{"id": "code", "type": "text", "rules": []any{map[string]any{"expr": "ok_fn(item(''))", "message": "Must start with VIP-"}}},
				map[string]any{"id": "tier", "type": "text", "section": "vip", "defaultExpr": "param('/vipEnabled')"},
			},
		}),
	}, customRoot, nil, nil)
	res, err := eng.Evaluate(customGraph, json.RawMessage(`{"code":"BAD"}`))
	if err != nil {
		t.Fatalf("custom Evaluate failed: %v", err)
	}
	if res.Valid || len(res.Errors) != 1 || res.Errors[0].Message != "Must start with VIP-" {
		t.Fatalf("unexpected custom func validation result: %+v", res)
	}
	okRes, err := eng.Evaluate(customGraph, json.RawMessage(`{"code":"VIP-99"}`))
	if err != nil {
		t.Fatalf("custom Evaluate VIP-99 failed: %v", err)
	}
	if !okRes.Valid || len(okRes.Errors) != 0 {
		t.Fatalf("expected valid result for VIP-99, got %+v", okRes)
	}

	// Runtime type & format checks (text, boolean, date, strict email, nested name pointers, action visibleWhen->disabledWhen guard)
	typeRoot := engine.Reference{Kind: ui.DefaultKindID, ID: "type_ui", Version: "1.0.0"}
	typeGraph := resolveUIGraph(t, reg, []engine.Definition{
		makeUIDef(t, ui.DefaultParameterKindID, "cfg", "1.0.0", map[string]any{"ok": true}),
		makeUIDef(t, ui.DefaultKindID, "type_ui", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": ui.DefaultParameterKindID, "id": "cfg", "version": "1.0.0"},
			"title":      "Typed Form",
			"fields": []any{
				map[string]any{"id": "nick", "type": "text"},
				map[string]any{"id": "flag", "type": "boolean"},
				map[string]any{"id": "born", "type": "date"},
				map[string]any{"id": "custEmail", "name": "/customer/email", "type": "email"},
			},
			"actions": []any{
				map[string]any{
					"id":           "hiddenAct",
					"kind":         "link",
					"label":        "Support",
					"href":         "/support",
					"visibleWhen":  "has_param('/featureFlag') && param('/featureFlag') == true",
					"disabledWhen": "param('/featureFlag') == false",
				},
			},
		}),
	}, typeRoot, nil, nil)

	invalidTyped, err := ui.Evaluate(typeGraph, json.RawMessage(`{
		"nick": 123,
		"flag": "yes",
		"born": "2023-02-29",
		"customer": {"email": "bad@domain..com"}
	}`))
	if err != nil {
		t.Fatalf("typeGraph invalid evaluate failed: %v", err)
	}
	if invalidTyped.Valid || len(invalidTyped.Errors) != 4 {
		t.Fatalf("expected 4 type/format errors, got valid=%v errors=%+v", invalidTyped.Valid, invalidTyped.Errors)
	}
	if len(invalidTyped.Actions) != 1 || invalidTyped.Actions[0].Visible || invalidTyped.Actions[0].Disabled {
		t.Fatalf("expected hidden action with skipped disabledWhen, got %+v", invalidTyped.Actions)
	}

	validTyped, err := ui.Evaluate(typeGraph, json.RawMessage(`{
		"nick": "ace",
		"flag": true,
		"born": "2024-02-29",
		"customer": {"email": "nest@example.com"}
	}`))
	if err != nil {
		t.Fatalf("typeGraph valid evaluate failed: %v", err)
	}
	if !validTyped.Valid || validTyped.Values["custEmail"] != "nest@example.com" {
		t.Fatalf("expected valid typed result with nested email value, got valid=%v vals=%+v errs=%+v", validTyped.Valid, validTyped.Values, validTyped.Errors)
	}
}

func TestUIConcurrentEvaluateAndImmutability(t *testing.T) {
	graph := samplePacklessUIGraph(t)
	compiled, err := ui.Compile(graph)
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]any{
		"email":         "concurrent@example.com",
		"age":           json.Number("30"),
		"role":          "editor",
		"tags":          []any{"alpha"},
		"enableBilling": true,
	}

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, evalErr := compiled.EvaluateMap(input)
			if evalErr != nil {
				errs <- evalErr
				return
			}
			if !res.Valid {
				errs <- fmt.Errorf("expected valid result, got %+v", res.Errors)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}

	// Mutating returned Result maps/slices must not affect CompiledUI or input.
	first, err := compiled.EvaluateMap(input)
	if err != nil {
		t.Fatal(err)
	}
	if tagsSlice, ok := first.Values["tags"].([]any); ok {
		tagsSlice[0] = "MUTATED"
	}
	first.Values["injected"] = true
	for i := range first.Fields {
		if first.Fields[i].ID == "role" && len(first.Fields[i].Options) > 0 {
			first.Fields[i].Options[0].Label = "HACKED"
		}
		if first.Fields[i].ID == "tags" {
			if fTags, ok := first.Fields[i].Value.([]any); ok {
				fTags[0] = "MUTATED_FIELD"
			}
		}
	}
	delete(first.FieldProvenance, "/spec/title")

	second, err := compiled.EvaluateMap(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := second.Values["injected"]; leaked {
		t.Fatalf("result Values mutation leaked across evaluations")
	}
	if secondTags, _ := second.Values["tags"].([]any); len(secondTags) != 1 || secondTags[0] != "alpha" {
		t.Fatalf("expected tags=['alpha'] unmutated, got %+v", secondTags)
	}
	if inputTags, _ := input["tags"].([]any); len(inputTags) != 1 || inputTags[0] != "alpha" {
		t.Fatalf("expected caller input map untouched, got %+v", inputTags)
	}
	for _, f := range second.Fields {
		if f.ID == "role" && f.Options[0].Label != "Viewer" {
			t.Fatalf("expected compiled role option unmutated, got %+v", f.Options[0])
		}
	}
	if _, ok := second.FieldProvenance["/spec/title"]; !ok {
		t.Fatalf("expected FieldProvenance['/spec/title'] preserved after previous result mutation")
	}
}

func TestUILimits(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := ui.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}

	eng := ui.NewEngine()
	if err := eng.SetLimits(ui.Limits{
		MaxSections:        1,
		MaxFields:          2,
		MaxOptionsPerField: 2,
		MaxRulesPerField:   1,
		MaxActions:         1,
		ExprLimits:         expr.Limits{MaxEvalSteps: 3},
	}); err != nil {
		t.Fatal(err)
	}

	checkCode := func(name string, spec map[string]any, want string, evalInput json.RawMessage) {
		t.Helper()
		root := engine.Reference{Kind: ui.DefaultKindID, ID: name, Version: "1.0.0"}
		graph := resolveUIGraph(t, reg, []engine.Definition{
			makeUIDef(t, ui.DefaultKindID, name, "1.0.0", spec),
		}, root, nil, nil)
		if evalInput == nil {
			if err := eng.Validate(graph); !engine.HasCode(err, want) {
				t.Fatalf("%s: expected %s, got %v", name, want, err)
			}
			return
		}
		if _, err := eng.Evaluate(graph, evalInput); !engine.HasCode(err, want) {
			t.Fatalf("%s: expected %s at evaluate, got %v", name, want, err)
		}
	}

	checkCode("too_many_sections", map[string]any{
		"title": "S",
		"sections": []any{
			map[string]any{"id": "s1", "title": "1"},
			map[string]any{"id": "s2", "title": "2"},
		},
		"fields": []any{map[string]any{"id": "f1", "type": "text"}},
	}, ui.CodeUILimitExceeded, nil)

	checkCode("too_many_fields", map[string]any{
		"title": "F",
		"fields": []any{
			map[string]any{"id": "f1", "type": "text"},
			map[string]any{"id": "f2", "type": "text"},
			map[string]any{"id": "f3", "type": "text"},
		},
	}, ui.CodeUILimitExceeded, nil)

	checkCode("too_many_options", map[string]any{
		"title": "O",
		"fields": []any{
			map[string]any{
				"id":   "f1",
				"type": "select",
				"options": []any{
					map[string]any{"value": "a"},
					map[string]any{"value": "b"},
					map[string]any{"value": "c"},
				},
			},
		},
	}, ui.CodeUILimitExceeded, nil)

	checkCode("too_many_rules", map[string]any{
		"title": "R",
		"fields": []any{
			map[string]any{
				"id":   "f1",
				"type": "text",
				"rules": []any{
					map[string]any{"expr": "true", "message": "m1"},
					map[string]any{"expr": "true", "message": "m2"},
				},
			},
		},
	}, ui.CodeUILimitExceeded, nil)

	checkCode("too_many_actions", map[string]any{
		"title":  "A",
		"fields": []any{map[string]any{"id": "f1", "type": "text"}},
		"actions": []any{
			map[string]any{"id": "a1", "kind": "submit", "label": "1"},
			map[string]any{"id": "a2", "kind": "reset", "label": "2"},
		},
	}, ui.CodeUILimitExceeded, nil)

	checkCode("expr_cap", map[string]any{
		"title": "E",
		"fields": []any{
			map[string]any{"id": "f1", "type": "number", "valueExpr": "1 + 2 + 3"},
		},
	}, expr.CodeExprLimitExceeded, json.RawMessage(`{}`))
}
