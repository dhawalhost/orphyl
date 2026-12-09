package transform_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
	"github.com/dhawalhost/orphyl/transform"
)

func setupPacklessPipeline(t *testing.T, paramSpec, pipelineSpec string, ov *engine.Overlay) (engine.ResolvedGraph, *transform.CompiledPipeline) {
	t.Helper()

	reg := engine.NewKindRegistry()
	if err := transform.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	var overlays []engine.Overlay
	var scope engine.Scope
	if paramSpec != "" {
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       transform.DefaultParameterKindID,
			Metadata:   engine.Metadata{ID: "cfg", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(paramSpec),
		}); err != nil {
			t.Fatal(err)
		}
	}
	pipeDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       transform.DefaultKindID,
		Metadata:   engine.Metadata{ID: "pipe", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(pipelineSpec),
	}
	if _, err := store.Put(pipeDef); err != nil {
		t.Fatal(err)
	}
	if ov != nil {
		overlays = []engine.Overlay{*ov}
		scope = ov.Spec.Scope
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(pipeDef.Ref(), scope, overlays)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := transform.Compile(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return resolved, cp
}

func TestTransformBuildPipelineAllOps(t *testing.T) {
	paramSpec := `{
		"currency": "EUR",
		"tax": 1.2,
		"includeAudit": true,
		"tag": "eu-v1"
	}`
	pipelineSpec := `{
		"parameters": {"kind": "mapping_config", "id": "cfg", "version": "1.0.0"},
		"mode": "build",
		"steps": [
			{
				"id": "copy_id",
				"op": "copy",
				"from": "/id",
				"target": "/orderId",
				"required": true
			},
			{
				"id": "copy_note_default",
				"op": "copy",
				"from": "/note",
				"target": "/note",
				"default": "none"
			},
			{
				"id": "copy_optional_skip",
				"op": "copy",
				"from": "/absent",
				"target": "/absent"
			},
			{
				"id": "set_currency",
				"op": "set",
				"target": "/currency",
				"param": "/currency"
			},
			{
				"id": "set_omit_null",
				"op": "set",
				"target": "/nullable",
				"value": null,
				"omitIfNull": true
			},
			{
				"id": "set_audit_expr",
				"op": "set",
				"when": "param('/includeAudit') == true",
				"target": "/audit/key",
				"expr": "concat(out('/orderId'), ':', param('/tag'))"
			},
			{
				"id": "set_skipped_when",
				"op": "set",
				"when": "false",
				"target": "/neverWritten",
				"value": "bad"
			},
			{
				"id": "project_root",
				"op": "project",
				"target": "",
				"template": {
					"summary": {
						"email": {"$expr": "lower(trim(input('/email')))"},
						"currencyTag": {"$param": "/tag"}
					}
				}
			},
			{
				"id": "map_items",
				"op": "map-array",
				"from": "/items",
				"target": "/lines",
				"filter": "item('/qty') > 0",
				"itemTemplate": {
					"sku": {"$expr": "upper(item('/sku'))"},
					"total": {"$expr": "round(item('/price') * item('/qty') * param('/tax'), 2)"}
				}
			},
			{
				"id": "map_tags",
				"op": "map-array",
				"from": "/rawTags",
				"target": "/tags",
				"itemExpr": "upper(item(''))"
			},
			{
				"id": "copy_from_out",
				"op": "copy",
				"source": "out",
				"from": "/orderId",
				"target": "/meta/copiedId"
			},
			{
				"id": "set_temp",
				"op": "set",
				"target": "/temp",
				"value": 123
			},
			{
				"id": "remove_temp",
				"op": "remove",
				"target": "/temp"
			},
			{
				"id": "remove_absent",
				"op": "remove",
				"target": "/doesNotExist"
			}
		]
	}`

	resolved, cp := setupPacklessPipeline(t, paramSpec, pipelineSpec, nil)
	rawInput := json.RawMessage(`{
		"id": "ord-100",
		"email": "  Bob@Example.COM ",
		"items": [
			{"sku": "cpu", "qty": 2, "price": 10.125},
			{"sku": "zero", "qty": 0, "price": 50}
		],
		"rawTags": ["fast", "vip"]
	}`)

	res, err := cp.Execute(rawInput)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	resEval, err := transform.Execute(resolved, rawInput)
	if err != nil {
		t.Fatalf("transform.Execute failed: %v", err)
	}

	b1, _ := engine.CanonicalMarshal(res)
	b2, _ := engine.CanonicalMarshal(resEval)
	if string(b1) != string(b2) {
		t.Fatalf("CompiledPipeline.Execute mismatch vs transform.Execute:\ngot:  %s\nwant: %s", b1, b2)
	}

	if res.Mode != transform.ModeBuild {
		t.Fatalf("expected build mode, got %q", res.Mode)
	}
	if res.Output["orderId"] != "ord-100" || res.Output["note"] != "none" || res.Output["currency"] != "EUR" {
		t.Fatalf("unexpected scalar outputs: %#v", res.Output)
	}
	if _, exists := res.Output["nullable"]; exists {
		t.Fatalf("expected omitIfNull to skip writing /nullable")
	}
	if _, exists := res.Output["neverWritten"]; exists {
		t.Fatalf("expected when=false step not to write /neverWritten")
	}
	if _, exists := res.Output["temp"]; exists {
		t.Fatalf("expected remove op to delete /temp")
	}

	meta, _ := res.Output["meta"].(map[string]any)
	if meta["copiedId"] != "ord-100" {
		t.Fatalf("expected copy from out to produce /meta/copiedId, got %#v", meta)
	}
	audit, _ := res.Output["audit"].(map[string]any)
	if audit["key"] != "ord-100:eu-v1" {
		t.Fatalf("unexpected audit key: %#v", audit)
	}
	summary, _ := res.Output["summary"].(map[string]any)
	if summary["email"] != "bob@example.com" || summary["currencyTag"] != "eu-v1" {
		t.Fatalf("unexpected projected summary: %#v", summary)
	}

	lines, _ := res.Output["lines"].([]any)
	if len(lines) != 1 {
		t.Fatalf("expected 1 filtered line item, got %#v", lines)
	}
	line0 := lines[0].(map[string]any)
	if line0["sku"] != "CPU" || !engine.DeepEqualJSON(line0["total"], json.Number("24.3")) {
		t.Fatalf("unexpected line0: %#v", line0)
	}

	if _, ok := res.ParameterProvenance["/spec/tax"]; !ok {
		t.Fatalf("expected /spec/tax provenance recorded, got %+v", res.ParameterProvenance)
	}
	if _, ok := res.ParameterProvenance["/spec/includeAudit"]; !ok {
		t.Fatalf("expected /spec/includeAudit provenance recorded, got %+v", res.ParameterProvenance)
	}

	// Verify skipped trace metadata
	var sawWhenSkip, sawRemoveAbsent bool
	for _, tr := range res.Trace {
		if tr.StepID == "set_skipped_when" && tr.Skipped && !tr.Applied {
			sawWhenSkip = true
		}
		if tr.StepID == "remove_absent" && tr.Skipped && !tr.Applied {
			sawRemoveAbsent = true
		}
	}
	if !sawWhenSkip || !sawRemoveAbsent {
		t.Fatalf("expected skipped traces on set_skipped_when & remove_absent, got %+v", res.Trace)
	}
}

func TestTransformPatchModeAndInputImmutability(t *testing.T) {
	pipelineSpec := `{
		"mode": "patch",
		"steps": [
			{"id": "rm_secret", "op": "remove", "target": "/secret"},
			{"id": "normalize_user", "op": "set", "target": "/user", "expr": "lower(input('/user'))"},
			{"id": "filter_empty", "op": "map-array", "from": "/missing", "target": "/items", "itemExpr": "item('')", "omitIfMissing": true},
			{"id": "empty_match", "op": "map-array", "from": "/nums", "target": "/bigNums", "filter": "item('') > 100", "itemExpr": "item('')"}
		]
	}`
	_, cp := setupPacklessPipeline(t, "", pipelineSpec, nil)

	origInput := map[string]any{
		"user":   "ALICE",
		"secret": "top-secret",
		"keep":   map[string]any{"nested": true},
		"nums":   []any{1, 2, 3},
	}
	res, err := cp.ExecuteMap(origInput)
	if err != nil {
		t.Fatalf("ExecuteMap failed: %v", err)
	}
	if res.Mode != transform.ModePatch {
		t.Fatalf("expected patch mode, got %q", res.Mode)
	}
	if _, hasSecret := res.Output["secret"]; hasSecret {
		t.Fatalf("expected /secret removed in output")
	}
	if origInput["secret"] != "top-secret" || origInput["user"] != "ALICE" {
		t.Fatalf("input map was mutated by ExecuteMap: %#v", origInput)
	}
	if res.Output["user"] != "alice" {
		t.Fatalf("expected normalized /user, got %#v", res.Output["user"])
	}
	bigNums, ok := res.Output["bigNums"].([]any)
	if !ok || bigNums == nil || len(bigNums) != 0 {
		t.Fatalf("expected non-nil empty []any for zero-match filter, got %#v", res.Output["bigNums"])
	}
}

func TestTransformOverlayArrayUpsertAndCustomFunc(t *testing.T) {
	pipelineSpec := `{
		"mode": "build",
		"steps": [
			{"id": "slug", "op": "set", "target": "/slug", "expr": "slugify(input('/title'))"},
			{"id": "temp", "op": "set", "target": "/temp", "value": "drop-me"}
		]
	}`
	ov := &engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "patch-steps", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: engine.Reference{Kind: transform.DefaultKindID, ID: "pipe", Version: "1.0.0"},
			Scope:  engine.Scope{"env": "prod"},
			Changes: json.RawMessage(`{
				"steps": [
					{"id": "temp", "$op": "remove"},
					{"id": "env_label", "op": "set", "target": "/env", "value": "production"}
				]
			}`),
		},
	}

	reg := engine.NewKindRegistry()
	if err := transform.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	pipeDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       transform.DefaultKindID,
		Metadata:   engine.Metadata{ID: "pipe", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(pipelineSpec),
	}
	if _, err := store.Put(pipeDef); err != nil {
		t.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(pipeDef.Ref(), engine.Scope{"env": "prod"}, []engine.Overlay{*ov})
	if err != nil {
		t.Fatal(err)
	}

	runner := transform.NewRunner()
	if err := runner.RegisterFunc("lower", func(args []any) (any, error) { return nil, nil }); !engine.HasCode(err, transform.CodeTransformInvalid) {
		t.Fatalf("expected %s overriding builtin func, got %v", transform.CodeTransformInvalid, err)
	}
	if err := runner.RegisterFunc("slugify", func(args []any) (any, error) {
		s, _ := args[0].(string)
		return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "-")), nil
	}); err != nil {
		t.Fatal(err)
	}

	cp, err := runner.Compile(resolved)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cp.Execute(json.RawMessage(`{"title": "Hello Orphyl World"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Output["slug"] != "hello-orphyl-world" || res.Output["env"] != "production" {
		t.Fatalf("unexpected overlaid pipeline output: %#v", res.Output)
	}
	if _, hasTemp := res.Output["temp"]; hasTemp {
		t.Fatalf("expected overlaid removal of temp step")
	}

	// Concurrent ExecuteMap safety under -race
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				r, err := cp.ExecuteMap(map[string]any{"title": "Concurrent Run"})
				if err != nil || r.Output["slug"] != "concurrent-run" {
					t.Errorf("concurrent ExecuteMap failed: %v %#v", err, r.Output)
				}
			}
		}()
	}
	wg.Wait()
}

func TestTransformValidationAndRuntimeErrors(t *testing.T) {
	t.Run("spec validation errors", func(t *testing.T) {
		cases := []struct {
			name string
			spec transform.PipelineSpec
			code string
		}{
			{
				name: "bad mode",
				spec: transform.PipelineSpec{Mode: "merge", Steps: []transform.Step{{ID: "s1", Op: transform.OpRemove, Target: "/x"}}},
				code: transform.CodeTransformInvalid,
			},
			{
				name: "unsupported op",
				spec: transform.PipelineSpec{Steps: []transform.Step{{ID: "s1", Op: "explode", Target: "/x"}}},
				code: transform.CodeTransformUnsupportedOp,
			},
			{
				name: "duplicate step id",
				spec: transform.PipelineSpec{Steps: []transform.Step{
					{ID: "s1", Op: transform.OpRemove, Target: "/a"},
					{ID: "s1", Op: transform.OpRemove, Target: "/b"},
				}},
				code: transform.CodeTransformInvalid,
			},
			{
				name: "root project non-object",
				spec: transform.PipelineSpec{Steps: []transform.Step{{ID: "s1", Op: transform.OpProject, Target: "", Template: []any{"bad"}}}},
				code: transform.CodeTransformTypeMismatch,
			},
			{
				name: "multi-key $param template object",
				spec: transform.PipelineSpec{
					Parameters: &engine.Reference{Kind: "mapping_config", ID: "cfg", Version: "1.0.0"},
					Steps: []transform.Step{{
						ID:       "s1",
						Op:       transform.OpProject,
						Target:   "/out",
						Template: map[string]any{"$param": "/a", "extra": 1},
					}},
				},
				code: transform.CodeTransformInvalid,
			},
			{
				name: "copy with both required and default",
				spec: transform.PipelineSpec{Steps: []transform.Step{{
					ID: "s1", Op: transform.OpCopy, From: "/a", Target: "/b", Required: true, Default: json.RawMessage(`"x"`),
				}}},
				code: transform.CodeTransformInvalid,
			},
		}
		for _, tc := range cases {
			err := transform.ValidateSpec("transform_pipeline/bad@1.0.0", tc.spec)
			if !engine.HasCode(err, tc.code) {
				t.Fatalf("%s: expected code %s, got %v", tc.name, tc.code, err)
			}
		}
	})

	t.Run("missing param path at Validate", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := transform.RegisterDefaultKinds(reg); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)
		_, _ = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: transform.DefaultParameterKindID,
			Metadata: engine.Metadata{ID: "cfg", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"present": true}`),
		})
		pipeDef := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: transform.DefaultKindID,
			Metadata: engine.Metadata{ID: "badparam", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec: json.RawMessage(`{
				"parameters": {"kind": "mapping_config", "id": "cfg", "version": "1.0.0"},
				"steps": [{"id": "s1", "op": "set", "target": "/x", "param": "/missing"}]
			}`),
		}
		if _, err := store.Put(pipeDef); err != nil {
			t.Fatal(err)
		}
		resolved, err := engine.NewResolver(reg, store).Resolve(pipeDef.Ref(), engine.Scope{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := transform.Validate(resolved); !engine.HasCode(err, transform.CodeTransformParamNotFound) {
			t.Fatalf("expected %s, got %v", transform.CodeTransformParamNotFound, err)
		}
	})

	t.Run("missing required input & type mismatch", func(t *testing.T) {
		_, cpReq := setupPacklessPipeline(t, "", `{"steps":[{"id":"s1","op":"copy","from":"/id","target":"/id","required":true}]}`, nil)
		if _, err := cpReq.Execute(json.RawMessage(`{}`)); !engine.HasCode(err, transform.CodeTransformMissingInput) {
			t.Fatalf("expected %s, got %v", transform.CodeTransformMissingInput, err)
		}

		_, cpArr := setupPacklessPipeline(t, "", `{"steps":[{"id":"s1","op":"map-array","from":"/items","target":"/items","itemExpr":"item('')"}]}`, nil)
		if _, err := cpArr.Execute(json.RawMessage(`{"items":"not-an-array"}`)); !engine.HasCode(err, transform.CodeTransformTypeMismatch) {
			t.Fatalf("expected %s, got %v", transform.CodeTransformTypeMismatch, err)
		}

		_, cpTrav := setupPacklessPipeline(t, "", `{"steps":[{"id":"s1","op":"set","target":"/a","value":"scalar"},{"id":"s2","op":"set","target":"/a/b","value":1}]}`, nil)
		if _, err := cpTrav.Execute(json.RawMessage(`{}`)); !engine.HasCode(err, transform.CodeTransformTypeMismatch) {
			t.Fatalf("expected %s on non-object traversal, got %v", transform.CodeTransformTypeMismatch, err)
		}
	})

	t.Run("null template and itemTemplate rejected by Kind schema", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := transform.RegisterDefaultKinds(reg); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)
		for _, spec := range []string{
			`{"steps":[{"id":"s1","op":"project","target":"/x","template":null}]}`,
			`{"steps":[{"id":"s1","op":"map-array","from":"/a","target":"/b","itemTemplate":null}]}`,
		} {
			if _, err := store.Put(engine.Definition{
				APIVersion: engine.APIVersionV1, Kind: transform.DefaultKindID,
				Metadata: engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
				Spec:     json.RawMessage(spec),
			}); !engine.HasCode(err, engine.CodeSchemaValidationFailed) {
				t.Fatalf("expected %s for %s, got %v", engine.CodeSchemaValidationFailed, spec, err)
			}
		}
	})

	t.Run("ExecuteMap native Go numerics and optional has_param", func(t *testing.T) {
		pipeSpec := `{
			"parameters": {"kind": "mapping_config", "id": "cfg", "version": "1.0.0"},
			"steps": [
				{
					"id": "match_qty",
					"op": "set",
					"when": "input('/qty') == 2 && contains(input('/tags'), 'vip')",
					"target": "/matched",
					"value": true
				},
				{
					"id": "opt_feature",
					"op": "set",
					"when": "has_param('/featureFlag')",
					"target": "/feature",
					"expr": "param('/featureFlag')"
				}
			]
		}`
		_, cp := setupPacklessPipeline(t, `{"currency":"USD"}`, pipeSpec, nil)
		res, err := cp.ExecuteMap(map[string]any{
			"qty":  2,
			"tags": []any{"vip", "fast"},
		})
		if err != nil {
			t.Fatalf("ExecuteMap failed: %v", err)
		}
		if res.Output["matched"] != true {
			t.Fatalf("expected matched=true for native int equality, got %#v", res.Output)
		}
		if _, exists := res.Output["feature"]; exists {
			t.Fatalf("expected optional has_param step to be skipped cleanly")
		}
	})
}

func TestTransformLimits(t *testing.T) {
	runner := transform.NewRunner()
	if err := runner.SetLimits(transform.Limits{
		MaxSteps:         2,
		MaxArrayItems:    2,
		MaxTemplateDepth: 2,
		ExprLimits:       expr.Limits{MaxEvalSteps: 3},
	}); err != nil {
		t.Fatal(err)
	}

	reg := engine.NewKindRegistry()
	if err := transform.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	resolveOne := func(id, specJSON string) engine.ResolvedGraph {
		def := engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       transform.DefaultKindID,
			Metadata:   engine.Metadata{ID: id, Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(specJSON),
		}
		if _, err := store.Put(def); err != nil {
			t.Fatal(err)
		}
		res, err := engine.NewResolver(reg, store).Resolve(def.Ref(), engine.Scope{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	manySteps := resolveOne("many_steps", `{"steps":[{"id":"s1","op":"set","target":"/a","value":1},{"id":"s2","op":"set","target":"/b","value":2},{"id":"s3","op":"set","target":"/c","value":3}]}`)
	if err := runner.Validate(manySteps); !engine.HasCode(err, transform.CodeTransformLimitExceeded) {
		t.Fatalf("expected %s for MaxSteps, got %v", transform.CodeTransformLimitExceeded, err)
	}

	deepTmpl := resolveOne("deep_tmpl", `{"steps":[{"id":"s1","op":"project","target":"/out","template":{"a":{"b":{"c":1}}}}]}`)
	if err := runner.Validate(deepTmpl); !engine.HasCode(err, transform.CodeTransformLimitExceeded) {
		t.Fatalf("expected %s for MaxTemplateDepth, got %v", transform.CodeTransformLimitExceeded, err)
	}

	mapPipe := resolveOne("map_pipe", `{"steps":[{"id":"m1","op":"map-array","from":"/items","target":"/out","itemExpr":"item('')"}]}`)
	if _, err := runner.Execute(mapPipe, json.RawMessage(`{"items":[1,2,3]}`)); !engine.HasCode(err, transform.CodeTransformLimitExceeded) {
		t.Fatalf("expected %s for MaxArrayItems, got %v", transform.CodeTransformLimitExceeded, err)
	}

	exprPipe := resolveOne("expr_pipe", `{"steps":[{"id":"e1","op":"set","target":"/v","expr":"1 + 2 + 3"}]}`)
	if _, err := runner.Execute(exprPipe, json.RawMessage(`{}`)); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for ExprLimits.MaxEvalSteps, got %v", expr.CodeExprLimitExceeded, err)
	}
}
