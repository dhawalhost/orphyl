package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
	"github.com/dhawalhost/orphyl/workflow"
)

func mustJSON(t testing.TB, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return b
}

func makeDef(t testing.TB, kind, id, version string, spec any) engine.Definition {
	t.Helper()
	return engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       kind,
		Metadata: engine.Metadata{
			ID:          id,
			Version:     version,
			KindVersion: "1.0.0",
		},
		Spec: mustJSON(t, spec),
	}
}

func resolveWorkflowGraph(
	t testing.TB,
	reg *engine.KindRegistry,
	defs []engine.Definition,
	root engine.Reference,
	scope engine.Scope,
	overlays []engine.Overlay,
) engine.ResolvedGraph {
	t.Helper()
	store := engine.NewDefinitionStore(reg)
	for _, def := range defs {
		if _, err := store.Put(def); err != nil {
			t.Fatalf("save definition %s: %v", def.Ref(), err)
		}
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(root, scope, overlays)
	if err != nil {
		t.Fatalf("resolve graph %s: %v", root, err)
	}
	return resolved
}

func fullPacklessDefs(t testing.TB) (engine.Reference, []engine.Definition) {
	t.Helper()
	wfRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "order_flow", Version: "1.0.0"}
	defs := []engine.Definition{
		makeDef(t, decision.DefaultParameterKindID, "limits", "1.0.0", map[string]any{
			"max_auto_approve_amount": 500,
			"max_risk_score":          40,
			"allowed_regions":         []string{"US", "EU"},
		}),
		makeDef(t, decision.DefaultKindID, "triage", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": decision.DefaultParameterKindID, "id": "limits", "version": "1.0.0"},
			"hitPolicy":  "first",
			"rules": []any{
				map[string]any{
					"id": "approve",
					"when": map[string]any{
						"all": []any{
							map[string]any{"field": "/amount", "op": "lte", "param": "/max_auto_approve_amount"},
							map[string]any{"field": "/riskScore", "op": "lte", "param": "/max_risk_score"},
							map[string]any{"field": "/region", "op": "in", "param": "/allowed_regions"},
						},
					},
					"output": map[string]any{"route": "approved"},
				},
			},
			"defaultOutput": map[string]any{"route": "review"},
		}),
		makeDef(t, transform.DefaultParameterKindID, "map_cfg", "1.0.0", map[string]any{
			"currency": "USD",
			"factor":   1.1,
		}),
		makeDef(t, transform.DefaultKindID, "shape", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": transform.DefaultParameterKindID, "id": "map_cfg", "version": "1.0.0"},
			"mode":       "build",
			"steps": []any{
				map[string]any{"id": "copy_id", "op": "copy", "from": "/id", "target": "/id", "required": true},
				map[string]any{"id": "copy_route", "op": "copy", "from": "/route", "target": "/route", "required": true},
				map[string]any{"id": "set_curr", "op": "set", "param": "/currency", "target": "/currency"},
				map[string]any{"id": "set_total", "op": "set", "expr": "round(input('/amount') * param('/factor'), 2)", "target": "/total"},
			},
		}),
		makeDef(t, template.DefaultParameterKindID, "tpl_vars", "1.0.0", map[string]any{
			"currency": "CAD", // intentionally same key name as map_cfg/currency to verify per-step provenance isolation
			"brand":    "OrphylStore",
		}),
		makeDef(t, template.DefaultKindID, "msg_tpl", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": template.DefaultParameterKindID, "id": "tpl_vars", "version": "1.0.0"},
			"format":     "plain",
			"slots":      map[string]any{"prefix": "Confirmation:"},
			"body":       "[{{ param('/brand') }}] {{@slot prefix}} Order {{ input('/id') }} -> {{ input('/total') }} {{ param('/currency') }} ({{ input('/route') }})",
		}),
		makeDef(t, workflow.DefaultParameterKindID, "wf_cfg", "1.0.0", map[string]any{
			"channel": "webhook",
			"currency": "GBP", // intentionally same key name at workflow level too
			"nested": map[string]any{
				"flag":  true,
				"label": "v1",
			},
		}),
		makeDef(t, workflow.DefaultKindID, "order_flow", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": workflow.DefaultParameterKindID, "id": "wf_cfg", "version": "1.0.0"},
			"steps": []any{
				// Deliberately out-of-order declaration to test deterministic topological sort
				map[string]any{
					"id":              "summary",
					"type":            "set",
					"dependsOn":       []string{"notify", "escalate"},
					"runOnSkippedDep": true,
					"set": map[string]any{
						"route":        map[string]any{"$expr": "out('/triage/output/route')"},
						"notifyStatus": map[string]any{"$expr": "out('/notify/status')"},
						"reviewStatus": map[string]any{"$expr": "out('/escalate/status')"},
						"wfCurrency":   map[string]any{"$param": "/currency"},
					},
				},
				map[string]any{
					"id":        "notify",
					"type":      "action",
					"dependsOn": []string{"render"},
					"action":    "dispatch",
					"inputMap": map[string]any{
						"channel": map[string]any{"$param": "/channel"},
						"text":    map[string]any{"$expr": "out('/render/output/rendered')"},
					},
				},
				map[string]any{
					"id":        "escalate",
					"type":      "set",
					"dependsOn": []string{"triage"},
					"when":      "out('/triage/output/route') != 'approved' && has_param('/nested')",
					"set": map[string]any{
						"queue":      "manual",
						"metaLabel":  map[string]any{"$expr": "param('/nested')"},
					},
				},
				map[string]any{
					"id":          "render",
					"type":        "template",
					"dependsOn":   []string{"shape"},
					"when":        "out('/triage/output/route') == 'approved'",
					"templateRef": map[string]any{"kind": template.DefaultKindID, "id": "msg_tpl", "version": "1.0.0"},
					"inputExpr":   "out('/shape/output')",
				},
				map[string]any{
					"id":           "shape",
					"type":         "transform",
					"dependsOn":    []string{"triage"},
					"transformRef": map[string]any{"kind": transform.DefaultKindID, "id": "shape", "version": "1.0.0"},
					"inputMap": map[string]any{
						"id":     map[string]any{"$expr": "input('/id')"},
						"amount": map[string]any{"$expr": "input('/amount')"},
						"route":  map[string]any{"$expr": "out('/triage/output/route')"},
					},
				},
				map[string]any{
					"id":          "triage",
					"type":        "decision",
					"decisionRef": map[string]any{"kind": decision.DefaultKindID, "id": "triage", "version": "1.0.0"},
				},
			},
			"output": map[string]any{
				"id":       map[string]any{"$expr": "input('/id')"},
				"route":    map[string]any{"$expr": "out('/triage/output/route')"},
				"notified": map[string]any{"$expr": "has_out('/notify/output') ? out('/notify/output') : null"},
				"summary":  map[string]any{"$expr": "out('/summary/output')"},
			},
		}),
	}
	return wfRef, defs
}

func TestWorkflowRegisterAllDefaultKindsAndFullDAG(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		t.Fatalf("RegisterAllDefaultKinds failed: %v", err)
	}

	wfRef, defs := fullPacklessDefs(t)
	graph := resolveWorkflowGraph(t, reg, defs, wfRef, nil, nil)

	eng := workflow.NewEngine()
	var called int
	var receivedInput map[string]any
	if err := eng.RegisterAction("dispatch", func(_ context.Context, in map[string]any, params any) (any, error) {
		called++
		receivedInput = in
		if params == nil {
			t.Fatal("expected workflow params passed to ActionFunc")
		}
		return map[string]any{"dispatched": true, "channel": in["channel"]}, nil
	}); err != nil {
		t.Fatalf("RegisterAction: %v", err)
	}

	cw, err := eng.Compile(graph)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	// Lowest declaration index tie-breaking: triage (index 5) only root, then shape (4) vs escalate (2) -> escalate(2) comes before shape(4)!
	gotOrder := cw.ExecutionOrder()
	wantOrder := []string{"triage", "escalate", "shape", "render", "notify", "summary"}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("unexpected ExecutionOrder: got %v, want %v", gotOrder, wantOrder)
	}

	res, err := cw.Run(context.Background(), json.RawMessage(`{"id":"o-1","amount":200,"riskScore":10,"region":"US"}`))
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if called != 1 {
		t.Fatalf("expected action called once, got %d", called)
	}
	if receivedInput["channel"] != "webhook" {
		t.Fatalf("expected action channel 'webhook', got %v", receivedInput["channel"])
	}
	if res.Steps["escalate"].Status != workflow.StatusSkipped || res.Steps["escalate"].SkipReason != workflow.SkipReasonWhenFalse {
		t.Fatalf("expected escalate skipped by when_false, got %+v", res.Steps["escalate"])
	}
	if res.Steps["summary"].Status != workflow.StatusCompleted {
		t.Fatalf("expected summary completed via runOnSkippedDep, got %+v", res.Steps["summary"])
	}
	if got := res.Steps["render"].Output.(map[string]any)["rendered"]; got != "[OrphylStore] Confirmation: Order o-1 -> 220 CAD (approved)" {
		t.Fatalf("unexpected rendered message: %v", got)
	}
	// Verify child step provenance stays isolated per step and does not overwrite workflow-level /spec/currency
	if res.ParameterProvenance["/spec/currency"].Definition != "workflow_config/wf_cfg@1.0.0" {
		t.Fatalf("expected workflow-level /spec/currency provenance from wf_cfg, got %+v", res.ParameterProvenance)
	}
	if res.Steps["shape"].ParameterProvenance["/spec/currency"].Definition != "mapping_config/map_cfg@1.0.0" {
		t.Fatalf("expected shape step /spec/currency provenance from map_cfg, got %+v", res.Steps["shape"].ParameterProvenance)
	}
	if res.Steps["render"].ParameterProvenance["/spec/currency"].Definition != "template_vars/tpl_vars@1.0.0" {
		t.Fatalf("expected render step /spec/currency provenance from tpl_vars, got %+v", res.Steps["render"].ParameterProvenance)
	}

	// DryRun must NOT invoke ActionFunc
	dryRes, err := cw.RunWithOptions(context.Background(), json.RawMessage(`{"id":"o-2","amount":100,"riskScore":5,"region":"EU"}`), workflow.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	if called != 1 {
		t.Fatalf("expected action still called once after DryRun, got %d", called)
	}
	if !dryRes.DryRun || dryRes.Steps["notify"].Status != workflow.StatusDryRun {
		t.Fatalf("expected notify status dry_run, got %+v", dryRes.Steps["notify"])
	}

	// Dependency skip propagation on review path
	revRes, err := cw.Run(context.Background(), json.RawMessage(`{"id":"o-3","amount":9999,"riskScore":5,"region":"US"}`))
	if err != nil {
		t.Fatalf("review Run failed: %v", err)
	}
	if revRes.Steps["render"].SkipReason != workflow.SkipReasonWhenFalse {
		t.Fatalf("expected render skipped by when_false, got %+v", revRes.Steps["render"])
	}
	if revRes.Steps["notify"].Status != workflow.StatusSkipped || revRes.Steps["notify"].SkipReason != workflow.SkipReasonDependencySkipped {
		t.Fatalf("expected notify skipped by dependency_skipped, got %+v", revRes.Steps["notify"])
	}
	if revRes.Steps["escalate"].Status != workflow.StatusCompleted {
		t.Fatalf("expected escalate completed, got %+v", revRes.Steps["escalate"])
	}
}

func TestWorkflowDAGValidationErrors(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		steps    []any
		wantCode string
	}{
		{
			name: "two-node cycle",
			steps: []any{
				map[string]any{"id": "a", "type": "set", "dependsOn": []string{"b"}, "set": map[string]any{"x": 1}},
				map[string]any{"id": "b", "type": "set", "dependsOn": []string{"a"}, "set": map[string]any{"y": 2}},
			},
			wantCode: workflow.CodeWorkflowCycleDetected,
		},
		{
			name: "self cycle",
			steps: []any{
				map[string]any{"id": "a", "type": "set", "dependsOn": []string{"a"}, "set": map[string]any{"x": 1}},
			},
			wantCode: workflow.CodeWorkflowCycleDetected,
		},
		{
			name: "unknown dependency",
			steps: []any{
				map[string]any{"id": "a", "type": "set", "dependsOn": []string{"missing"}, "set": map[string]any{"x": 1}},
			},
			wantCode: workflow.CodeWorkflowUnknownDependency,
		},
		{
			name: "mutually exclusive inputExpr and inputMap",
			steps: []any{
				map[string]any{
					"id":        "act",
					"type":      "action",
					"action":    "do",
					"inputExpr": "input('/')",
					"inputMap":  map[string]any{"a": 1},
				},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "missing optional param without has_param guard",
			steps: []any{
				map[string]any{
					"id":  "s",
					"type": "set",
					"set": map[string]any{"x": map[string]any{"$param": "/doesNotExist"}},
				},
			},
			wantCode: workflow.CodeWorkflowParamNotFound,
		},
		{
			name: "step id containing slash",
			steps: []any{
				map[string]any{"id": "bad/id", "type": "set", "set": map[string]any{"x": 1}},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "step id containing tilde",
			steps: []any{
				map[string]any{"id": "bad~id", "type": "set", "set": map[string]any{"x": 1}},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "invalid action name with slash",
			steps: []any{
				map[string]any{"id": "act", "type": "action", "action": "send/email"},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "invalid action name with space",
			steps: []any{
				map[string]any{"id": "act", "type": "action", "action": "send email"},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "decision missing decisionRef",
			steps: []any{
				map[string]any{"id": "d", "type": "decision"},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "transform missing transformRef",
			steps: []any{
				map[string]any{"id": "tx", "type": "transform"},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "template missing templateRef",
			steps: []any{
				map[string]any{"id": "tpl", "type": "template"},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
		{
			name: "set with disallowed inputMap",
			steps: []any{
				map[string]any{
					"id":       "s",
					"type":     "set",
					"set":      map[string]any{"x": 1},
					"inputMap": map[string]any{"a": 1},
				},
			},
			wantCode: workflow.CodeWorkflowInvalid,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wfRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "bad_wf", Version: "1.0.0"}
			defs := []engine.Definition{
				makeDef(t, workflow.DefaultParameterKindID, "cfg", "1.0.0", map[string]any{"ok": true}),
				makeDef(t, workflow.DefaultKindID, "bad_wf", "1.0.0", map[string]any{
					"parameters": map[string]any{"kind": workflow.DefaultParameterKindID, "id": "cfg", "version": "1.0.0"},
					"steps":      tc.steps,
				}),
			}
			graph := resolveWorkflowGraph(t, reg, defs, wfRef, nil, nil)
			err := workflow.Validate(graph)
			if !engine.HasCode(err, tc.wantCode) {
				t.Fatalf("expected error code %s, got %v", tc.wantCode, err)
			}
		})
	}

	// Direct ResolvedGraph checks for Go-level defensive validation bypassing Kind schema
	directCases := []struct {
		name  string
		steps []any
	}{
		{
			name: "duplicate step id",
			steps: []any{
				map[string]any{"id": "dup", "type": "set", "set": map[string]any{"a": 1}},
				map[string]any{"id": "dup", "type": "set", "set": map[string]any{"b": 2}},
			},
		},
		{
			name: "duplicate dependsOn",
			steps: []any{
				map[string]any{"id": "first", "type": "set", "set": map[string]any{"a": 1}},
				map[string]any{"id": "second", "type": "set", "dependsOn": []string{"first", "first"}, "set": map[string]any{"b": 2}},
			},
		},
		{
			name: "unsupported step type",
			steps: []any{
				map[string]any{"id": "badtype", "type": "loop"},
			},
		},
	}
	for _, tc := range directCases {
		t.Run(tc.name, func(t *testing.T) {
			ref := engine.Reference{Kind: workflow.DefaultKindID, ID: "direct_bad", Version: "1.0.0"}
			graph := engine.ResolvedGraph{
				Root: ref,
				Definitions: map[string]engine.ResolvedDefinition{
					ref.String(): {
						Definition: makeDef(t, workflow.DefaultKindID, "direct_bad", "1.0.0", map[string]any{
							"steps": tc.steps,
						}),
					},
				},
			}
			if err := workflow.Validate(graph); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
				t.Fatalf("expected WORKFLOW_INVALID for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestWorkflowOptionalParamHasParamAndCustomEngines(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}

	dEval := decision.NewEvaluator()
	if err := dEval.RegisterFunc("is_vip", func(args []any) (any, error) {
		return args[0] == "vip", nil
	}); err != nil {
		t.Fatal(err)
	}
	tRun := transform.NewRunner()
	if err := tRun.RegisterFunc("double_it", func(args []any) (any, error) {
		n, _ := args[0].(json.Number)
		f, _ := n.Float64()
		return f * 2, nil
	}); err != nil {
		t.Fatal(err)
	}
	tplRend := template.NewRenderer()
	if err := tplRend.RegisterFunc("shout", func(args []any) (any, error) {
		return strings.ToUpper(fmt.Sprint(args[0])) + "!", nil
	}); err != nil {
		t.Fatal(err)
	}

	eng := workflow.NewEngine(
		workflow.WithDecisionEvaluator(dEval),
		workflow.WithTransformRunner(tRun),
		workflow.WithTemplateRenderer(tplRend),
	)
	if err := eng.RegisterFunc("tag_wrap", func(args []any) (any, error) {
		return "[" + fmt.Sprint(args[0]) + "]", nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := eng.RegisterAction("fail_me", func(_ context.Context, _ map[string]any, _ any) (any, error) {
		return nil, errors.New("boom")
	}); err != nil {
		t.Fatal(err)
	}

	wfRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "custom_wf", Version: "1.0.0"}
	defs := []engine.Definition{
		makeDef(t, decision.DefaultKindID, "vip_dec", "1.0.0", map[string]any{
			"hitPolicy": "first",
			"rules": []any{
				map[string]any{
					"id":     "vip",
					"when":   map[string]any{"expr": "is_vip(input('/tier'))"},
					"output": map[string]any{"level": "gold"},
				},
			},
			"defaultOutput": map[string]any{"level": "std"},
		}),
		makeDef(t, transform.DefaultKindID, "dbl_tx", "1.0.0", map[string]any{
			"mode": "build",
			"steps": []any{
				map[string]any{"id": "s1", "op": "set", "expr": "double_it(input('/score'))", "target": "/doubled"},
				map[string]any{"id": "s2", "op": "copy", "from": "/level", "target": "/level"},
			},
		}),
		makeDef(t, template.DefaultKindID, "shout_tpl", "1.0.0", map[string]any{
			"format": "plain",
			"body":   "{{ shout(input('/level')) }}",
		}),
		makeDef(t, workflow.DefaultParameterKindID, "opt_cfg", "1.0.0", map[string]any{
			"nested": map[string]any{"region": "us"},
		}),
		makeDef(t, workflow.DefaultKindID, "custom_wf", "1.0.0", map[string]any{
			"parameters": map[string]any{"kind": workflow.DefaultParameterKindID, "id": "opt_cfg", "version": "1.0.0"},
			"steps": []any{
				map[string]any{
					"id":          "dec",
					"type":        "decision",
					"decisionRef": map[string]any{"kind": decision.DefaultKindID, "id": "vip_dec", "version": "1.0.0"},
				},
				map[string]any{
					"id":           "tx",
					"type":         "transform",
					"dependsOn":    []string{"dec"},
					"transformRef": map[string]any{"kind": transform.DefaultKindID, "id": "dbl_tx", "version": "1.0.0"},
					"inputMap": map[string]any{
						"score": map[string]any{"$expr": "input('/score')"},
						"level": map[string]any{"$expr": "tag_wrap(out('/dec/output/level'))"},
					},
				},
				map[string]any{
					"id":          "tpl",
					"type":        "template",
					"dependsOn":   []string{"tx"},
					"templateRef": map[string]any{"kind": template.DefaultKindID, "id": "shout_tpl", "version": "1.0.0"},
					"inputExpr":   "out('/tx/output')",
				},
				// Optional param missing from opt_cfg guarded by has_param in when
				map[string]any{
					"id":        "opt_step",
					"type":      "set",
					"dependsOn": []string{"tpl"},
					"when":      "has_param('/absentBranch') && has_param('/absentBranch/flag') && param('/absentBranch/flag') == true",
					"set":       map[string]any{"val": map[string]any{"$expr": "param('/absentBranch')"}},
				},
				// Object-param access recorded on Result.ParameterProvenance
				map[string]any{
					"id":        "obj_step",
					"type":      "set",
					"dependsOn": []string{"tpl"},
					"when":      "has_param('/nested')",
					"set":       map[string]any{"n": map[string]any{"$param": "/nested"}},
				},
			},
		}),
	}
	graph := resolveWorkflowGraph(t, reg, defs, wfRef, nil, nil)

	res, err := eng.Run(context.Background(), graph, json.RawMessage(`{"tier":"vip","score":15}`))
	if err != nil {
		t.Fatalf("custom engine Run failed: %v", err)
	}
	if res.Steps["opt_step"].Status != workflow.StatusSkipped {
		t.Fatalf("expected opt_step skipped, got %+v", res.Steps["opt_step"])
	}
	if res.Steps["tpl"].Output.(map[string]any)["rendered"] != "[GOLD]!" {
		t.Fatalf("expected '[GOLD]!', got %+v", res.Steps["tpl"].Output)
	}
	if _, ok := res.ParameterProvenance["/spec/nested/region"]; !ok {
		t.Fatalf("expected object param leaf provenance on /spec/nested/region, got %+v", res.ParameterProvenance)
	}

	// Context cancellation & action failure
	ctxCancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := eng.Run(ctxCancelled, graph, json.RawMessage(`{"tier":"vip","score":15}`)); !engine.HasCode(err, workflow.CodeWorkflowActionFailed) {
		t.Fatalf("expected WORKFLOW_ACTION_FAILED on cancelled ctx, got %v", err)
	}

	failWFRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "fail_wf", Version: "1.0.0"}
	failGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "fail_wf", "1.0.0", map[string]any{
			"steps": []any{map[string]any{"id": "f", "type": "action", "action": "fail_me"}},
		}),
	}, failWFRef, nil, nil)
	if _, err := eng.Run(context.Background(), failGraph, json.RawMessage(`{}`)); !engine.HasCode(err, workflow.CodeWorkflowActionFailed) {
		t.Fatalf("expected WORKFLOW_ACTION_FAILED on handler error, got %v", err)
	}
	if _, err := workflow.Run(context.Background(), failGraph, json.RawMessage(`{}`)); !engine.HasCode(err, workflow.CodeWorkflowUnknownAction) {
		t.Fatalf("expected WORKFLOW_UNKNOWN_ACTION on default engine, got %v", err)
	}
}

func TestWorkflowConcurrentRaceAndInputImmutability(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	wfRef, defs := fullPacklessDefs(t)
	graph := resolveWorkflowGraph(t, reg, defs, wfRef, nil, nil)

	eng := workflow.NewEngine()
	if err := eng.RegisterAction("dispatch", func(_ context.Context, in map[string]any, _ any) (any, error) {
		// Mutate input passed to action to ensure engine clones it cleanly
		in["mutated"] = true
		return map[string]any{"ok": true}, nil
	}); err != nil {
		t.Fatal(err)
	}

	cw, err := eng.Compile(graph)
	if err != nil {
		t.Fatal(err)
	}

	origInput := map[string]any{
		"id":        "conc-1",
		"amount":    json.Number("100"),
		"riskScore": json.Number("10"),
		"region":    "US",
	}

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, runErr := cw.RunMap(context.Background(), origInput)
			if runErr != nil {
				errs <- runErr
				return
			}
			if res.Output["route"] != "approved" {
				errs <- fmt.Errorf("unexpected route %v", res.Output["route"])
			}
		}()
	}
	wg.Wait()
	close(errs)
	for runErr := range errs {
		t.Fatalf("concurrent RunMap error: %v", runErr)
	}
	if _, mutated := origInput["mutated"]; mutated {
		t.Fatal("ActionFunc mutation leaked back into caller input map")
	}
}

func TestWorkflowRegisterAndRuntimeEdgeCases(t *testing.T) {
	// 1. RegisterFunc / RegisterAction validation errors
	var nilEng *workflow.Engine
	if err := nilEng.RegisterFunc("f", func([]any) (any, error) { return nil, nil }); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected WORKFLOW_INVALID on nil engine RegisterFunc, got %v", err)
	}
	if err := nilEng.RegisterAction("a", func(context.Context, map[string]any, any) (any, error) { return nil, nil }); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected WORKFLOW_INVALID on nil engine RegisterAction, got %v", err)
	}

	eng := workflow.NewEngine()
	for _, badFn := range []string{"", " bad", "a/b", "a@b", "fn()", "lower"} {
		if err := eng.RegisterFunc(badFn, func([]any) (any, error) { return nil, nil }); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
			t.Fatalf("expected WORKFLOW_INVALID for RegisterFunc(%q), got %v", badFn, err)
		}
	}
	if err := eng.RegisterFunc("valid_fn", nil); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected WORKFLOW_INVALID for nil fn, got %v", err)
	}
	if err := eng.RegisterFunc("valid_fn", func([]any) (any, error) { return "ok", nil }); err != nil {
		t.Fatalf("unexpected RegisterFunc error: %v", err)
	}
	if err := eng.RegisterFunc("valid_fn", func([]any) (any, error) { return "dup", nil }); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected duplicate RegisterFunc WORKFLOW_INVALID, got %v", err)
	}

	for _, badAct := range []string{"", " act", "send/email", "act@1", "act()"} {
		if err := eng.RegisterAction(badAct, func(context.Context, map[string]any, any) (any, error) { return nil, nil }); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
			t.Fatalf("expected WORKFLOW_INVALID for RegisterAction(%q), got %v", badAct, err)
		}
	}
	if err := eng.RegisterAction("valid_act", nil); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected WORKFLOW_INVALID for nil action, got %v", err)
	}
	if err := eng.RegisterAction("valid_act", func(context.Context, map[string]any, any) (any, error) { return "ok", nil }); err != nil {
		t.Fatalf("unexpected RegisterAction error: %v", err)
	}
	if err := eng.RegisterAction("valid_act", func(context.Context, map[string]any, any) (any, error) { return "dup", nil }); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected duplicate RegisterAction WORKFLOW_INVALID, got %v", err)
	}

	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}

	// 2. Non-boolean when & non-object inputExpr runtime errors
	nonBoolRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "nonbool", Version: "1.0.0"}
	nonBoolGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "nonbool", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "s", "type": "set", "when": "'not_a_bool'", "set": map[string]any{"x": 1}},
			},
		}),
	}, nonBoolRef, nil, nil)
	if _, err := workflow.Run(context.Background(), nonBoolGraph, json.RawMessage(`{}`)); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected WORKFLOW_INVALID on non-boolean when, got %v", err)
	}

	nonObjRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "nonobj", Version: "1.0.0"}
	nonObjGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "nonobj", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "a", "type": "action", "action": "noop", "inputExpr": "'scalar_not_map'"},
			},
		}),
	}, nonObjRef, nil, nil)
	if _, err := workflow.Run(context.Background(), nonObjGraph, json.RawMessage(`{}`)); !engine.HasCode(err, workflow.CodeWorkflowInvalid) {
		t.Fatalf("expected WORKFLOW_INVALID on non-object inputExpr, got %v", err)
	}

	// 3. Single-body empty template rendering still includes "rendered": ""
	emptyTplRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "empty_tpl_wf", Version: "1.0.0"}
	emptyTplGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, template.DefaultKindID, "blank", "1.0.0", map[string]any{
			"format": "plain",
			"body":   "{{#if false}}never{{/if}}",
		}),
		makeDef(t, workflow.DefaultKindID, "empty_tpl_wf", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{
					"id":          "render",
					"type":        "template",
					"templateRef": map[string]any{"kind": template.DefaultKindID, "id": "blank", "version": "1.0.0"},
				},
			},
		}),
	}, emptyTplRef, nil, nil)
	emptyRes, err := workflow.Run(context.Background(), emptyTplGraph, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("empty template render workflow failed: %v", err)
	}
	renderOut, ok := emptyRes.Steps["render"].Output.(map[string]any)
	if !ok {
		t.Fatalf("expected map output on template step, got %T", emptyRes.Steps["render"].Output)
	}
	val, hasRendered := renderOut["rendered"]
	if !hasRendered || val != "" {
		t.Fatalf("expected rendered key \"\", got present=%v val=%q", hasRendered, val)
	}

	// 4. Nested $expr inside inputMap clone isolation + map[string]string ActionFunc return normalization
	isoEng := workflow.NewEngine()
	if err := isoEng.RegisterAction("mutate_and_return_mapstr", func(_ context.Context, in map[string]any, _ any) (any, error) {
		nested := in["nested"].(map[string]any)
		nested["hacked"] = true
		return map[string]string{"statusText": "ok", "channel": "sms"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	isoRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "iso_wf", Version: "1.0.0"}
	isoGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "iso_wf", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{
					"id":     "act",
					"type":   "action",
					"action": "mutate_and_return_mapstr",
					"inputMap": map[string]any{
						"nested": map[string]any{"$expr": "input('/nested')"},
					},
				},
				map[string]any{
					"id":        "after",
					"type":      "set",
					"dependsOn": []string{"act"},
					"set": map[string]any{
						"statusText": map[string]any{"$expr": "out('/act/output/statusText')"},
					},
				},
			},
		}),
	}, isoRef, nil, nil)
	callerInput := map[string]any{"nested": map[string]any{"k": "v"}}
	isoCompiled, err := isoEng.Compile(isoGraph)
	if err != nil {
		t.Fatal(err)
	}
	isoRes, err := isoCompiled.RunMap(context.Background(), callerInput)
	if err != nil {
		t.Fatalf("iso workflow failed: %v", err)
	}
	if _, leaked := callerInput["nested"].(map[string]any)["hacked"]; leaked {
		t.Fatal("mutation to nested $expr inputMap leaked back to callerInput")
	}
	if isoRes.Output["statusText"] != "ok" {
		t.Fatalf("expected map[string]string field traversed by out(...), got %+v", isoRes.Output)
	}

	// 5. Omitted spec.Output when final step is skipped -> res.Output == nil; non-map slice output cloned cleanly
	skipLastRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "skip_last", Version: "1.0.0"}
	skipLastGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "skip_last", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "only", "type": "set", "when": "false", "set": map[string]any{"x": 1}},
			},
		}),
	}, skipLastRef, nil, nil)
	skipRes, err := workflow.Run(context.Background(), skipLastGraph, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("skip last workflow failed: %v", err)
	}
	if skipRes.Output != nil {
		t.Fatalf("expected nil Output when final step skipped and spec.Output omitted, got %+v", skipRes.Output)
	}

	sliceEng := workflow.NewEngine()
	_ = sliceEng.RegisterAction("ret_slice", func(context.Context, map[string]any, any) (any, error) {
		return []any{"a", "b"}, nil
	})
	sliceRef := engine.Reference{Kind: workflow.DefaultKindID, ID: "slice_last", Version: "1.0.0"}
	sliceGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "slice_last", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "s", "type": "action", "action": "ret_slice"},
			},
		}),
	}, sliceRef, nil, nil)
	sliceRes, err := sliceEng.Run(context.Background(), sliceGraph, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("slice workflow failed: %v", err)
	}
	sliceOut := sliceRes.Output["output"].([]any)
	sliceOut[0] = "mutated"
	if sliceRes.Steps["s"].Output.([]any)[0] != "a" {
		t.Fatal("mutating fallback wrapped slice output mutated StepResult.Output")
	}
}

func TestWorkflowLimits(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}

	eng := workflow.NewEngine(workflow.WithLimits(workflow.Limits{
		MaxSteps:         2,
		MaxTemplateDepth: 2,
		ExprLimits:       expr.Limits{MaxEvalSteps: 3},
	}))

	tooManySteps := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "many", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "s1", "type": "set", "set": map[string]any{"a": 1}},
				map[string]any{"id": "s2", "type": "set", "set": map[string]any{"b": 2}},
				map[string]any{"id": "s3", "type": "set", "set": map[string]any{"c": 3}},
			},
		}),
	}, engine.Reference{Kind: workflow.DefaultKindID, ID: "many", Version: "1.0.0"}, nil, nil)
	if err := eng.Validate(tooManySteps); !engine.HasCode(err, workflow.CodeWorkflowLimitExceeded) {
		t.Fatalf("expected %s for MaxSteps, got %v", workflow.CodeWorkflowLimitExceeded, err)
	}

	deepSet := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "deep", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "s1", "type": "set", "set": map[string]any{"a": map[string]any{"b": map[string]any{"c": 1}}}},
			},
		}),
	}, engine.Reference{Kind: workflow.DefaultKindID, ID: "deep", Version: "1.0.0"}, nil, nil)
	if err := eng.Validate(deepSet); !engine.HasCode(err, workflow.CodeWorkflowLimitExceeded) {
		t.Fatalf("expected %s for MaxTemplateDepth, got %v", workflow.CodeWorkflowLimitExceeded, err)
	}

	exprGraph := resolveWorkflowGraph(t, reg, []engine.Definition{
		makeDef(t, workflow.DefaultKindID, "expr_cap", "1.0.0", map[string]any{
			"steps": []any{
				map[string]any{"id": "s1", "type": "set", "set": map[string]any{"sum": map[string]any{"$expr": "1 + 2 + 3"}}},
			},
		}),
	}, engine.Reference{Kind: workflow.DefaultKindID, ID: "expr_cap", Version: "1.0.0"}, nil, nil)
	if _, err := eng.Run(context.Background(), exprGraph, json.RawMessage(`{}`)); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for ExprLimits.MaxEvalSteps, got %v", expr.CodeExprLimitExceeded, err)
	}
}
