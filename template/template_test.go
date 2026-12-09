package template_test

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
	"github.com/dhawalhost/orphyl/template"
)

func setupPacklessTemplate(t *testing.T, varSpec, tmplSpec string, overlays ...engine.Overlay) (engine.ResolvedGraph, *template.CompiledTemplate) {
	t.Helper()

	reg := engine.NewKindRegistry()
	if err := template.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	if varSpec != "" {
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       template.DefaultParameterKindID,
			Metadata:   engine.Metadata{ID: "vars", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(varSpec),
		}); err != nil {
			t.Fatal(err)
		}
	}
	tmplDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       template.DefaultKindID,
		Metadata:   engine.Metadata{ID: "tmpl", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(tmplSpec),
	}
	if _, err := store.Put(tmplDef); err != nil {
		t.Fatal(err)
	}

	var scope engine.Scope
	if len(overlays) > 0 {
		scope = overlays[0].Spec.Scope
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(tmplDef.Ref(), scope, overlays)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := template.Compile(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return resolved, ct
}

func TestTemplateFormatsEscapingAndRaw(t *testing.T) {
	t.Run("html escaping vs raw triple braces and slots", func(t *testing.T) {
		tmpl := `{
			"format": "html",
			"slots": {"badge": "<b>VIP</b>", "hello": "Hi"},
			"body": "{{@slot hello}} {{ input('/name') }} | {{{ input('/rawHtml') }}} | {{@slot badge}} | {{{@slot badge}}} | {{ slot('badge') }}"
		}`
		resolved, ct := setupPacklessTemplate(t, "", tmpl)
		raw := json.RawMessage(`{"name":"<script>x</script>","rawHtml":"<em>trusted</em>"}`)

		res, err := ct.Render(raw)
		if err != nil {
			t.Fatalf("Render failed: %v", err)
		}
		resDirect, err := template.Render(resolved, raw)
		if err != nil {
			t.Fatalf("template.Render failed: %v", err)
		}
		if res.Rendered != resDirect.Rendered {
			t.Fatalf("CompiledTemplate vs Render mismatch:\ngot:  %q\nwant: %q", res.Rendered, resDirect.Rendered)
		}

		want := "Hi &lt;script&gt;x&lt;/script&gt; | <em>trusted</em> | &lt;b&gt;VIP&lt;/b&gt; | <b>VIP</b> | &lt;b&gt;VIP&lt;/b&gt;"
		if res.Rendered != want {
			t.Fatalf("unexpected HTML output:\ngot:  %q\nwant: %q", res.Rendered, want)
		}
		if res.SlotProvenance["/spec/slots/hello"].Source != engine.ProvenanceSourceBase {
			t.Fatalf("expected base slot provenance, got %+v", res.SlotProvenance)
		}
	})

	t.Run("json string escaping", func(t *testing.T) {
		tmpl := `{
			"format": "json",
			"body": "{\"msg\":\"{{ input('/text') }}\",\"raw\":{{{ input('/rawJson') }}}"
		}`
		_, ct := setupPacklessTemplate(t, "", tmpl)
		res, err := ct.Render(json.RawMessage(`{"text":"line1\n\"quoted\"\\end","rawJson":"true}"}`))
		if err != nil {
			t.Fatal(err)
		}
		want := `{"msg":"line1\n\"quoted\"\\end","raw":true}`
		if res.Rendered != want {
			t.Fatalf("unexpected JSON template output:\ngot:  %s\nwant: %s", res.Rendered, want)
		}
	})

	t.Run("url RFC 3986 percent encoding", func(t *testing.T) {
		tmpl := `{
			"format": "url",
			"body": "https://api.example.com/search?q={{{ concat(input('/base'), '') }}}&tag={{ input('/tag') }}"
		}`
		_, ct := setupPacklessTemplate(t, "", tmpl)
		res, err := ct.Render(json.RawMessage(`{"base":"v1","tag":"hello world/a&b~1"}`))
		if err != nil {
			t.Fatal(err)
		}
		want := "https://api.example.com/search?q=v1&tag=hello%20world%2Fa%26b~1"
		if res.Rendered != want {
			t.Fatalf("unexpected URL template output:\ngot:  %q\nwant: %q", res.Rendered, want)
		}
	})

	t.Run("markdown and plain defaults", func(t *testing.T) {
		_, ctPlain := setupPacklessTemplate(t, "", `{"body":"Hi {{ input('/u') }}"}`)
		resP, err := ctPlain.RenderMap(map[string]any{"u": "<b>Bob</b>"})
		if err != nil || resP.Format != template.FormatPlain || resP.Rendered != "Hi <b>Bob</b>" {
			t.Fatalf("unexpected plain output: %+v %v", resP, err)
		}

		_, ctMD := setupPacklessTemplate(t, "", `{"format":"markdown","body":"# {{ input('/u') }}"}`)
		resM, err := ctMD.RenderMap(map[string]any{"u": "Orphyl"})
		if err != nil || resM.Format != template.FormatMarkdown || resM.Rendered != "# Orphyl" {
			t.Fatalf("unexpected markdown output: %+v %v", resM, err)
		}
	})
}

func TestTemplateControlFlowTrimCommentsAndLoops(t *testing.T) {
	vars := `{"tier":"gold","labels":{"support":"help@orphyl.dev","extra":"promo"}}`
	tmpl := `{
		"parameters": {"kind": "template_vars", "id": "vars", "version": "1.0.0"},
		"format": "plain",
		"body": "Header\n  {{-!-- ignore comment ---}}  \n{{#if input('/score') >= 90}}A{{#elseif input('/score') >= 80}}B{{#else if input('/score') >= 70}}C{{#else}}D{{/if}} | {{#if has_param('/labels/missing')}}{{ param('/labels/missing') }}{{#else}}no-missing{{/if}} | {{#each input('/groups')}}[{{ item('/name') }}:{{#each item('/items')}}{{ item('') }}{{#else}}none{{/each}}]{{#else}}EMPTY{{/each}}"
	}`
	_, ct := setupPacklessTemplate(t, vars, tmpl)

	res1, err := ct.Render(json.RawMessage(`{
		"score": 75,
		"groups": [
			{"name": "g1", "items": ["a", "b"]},
			{"name": "g2", "items": []}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	want1 := "HeaderC | no-missing | [g1:ab][g2:none]"
	if res1.Rendered != want1 {
		t.Fatalf("unexpected control flow output:\ngot:  %q\nwant: %q", res1.Rendered, want1)
	}

	// Empty top-level each + elseif + nil scalar + braces inside string literal
	res2, err := ct.RenderMap(map[string]any{
		"score":  85,
		"groups": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	want2 := "HeaderB | no-missing | EMPTY"
	if res2.Rendered != want2 {
		t.Fatalf("unexpected second render output:\ngot:  %q\nwant: %q", res2.Rendered, want2)
	}

	// Braces inside quoted string expressions + nil outer list
	_, ctQuoted := setupPacklessTemplate(t, "", `{"body":"{{ concat(\"{\", \"}}ok\") }}|{{#each input('/arr')}}{{ item('') }}{{#else}}fallback{{/each}}"}`)
	resQ, err := ctQuoted.Render(json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if resQ.Rendered != "{}}ok|fallback" {
		t.Fatalf("unexpected quoted delimiter output: %q", resQ.Rendered)
	}

	// Comments with apostrophes/quotes/braces + left-trim immediately after comment + boolean NOT expr
	_, ctComment := setupPacklessTemplate(t, "", `{"body":"Hello   {{!-- Don't \"break\" {{ anything }} --}} {{- !input('/inactive') }}|{{!input('/active')}}"}`)
	resC, err := ctComment.RenderMap(map[string]any{"inactive": false, "active": true})
	if err != nil {
		t.Fatal(err)
	}
	if resC.Rendered != "Hellotrue|false" {
		t.Fatalf("expected 'Hellotrue|false' after comment + left-trim + boolean negation, got %q", resC.Rendered)
	}
}

func TestTemplateOverlaysProvenanceRendererAndConcurrency(t *testing.T) {
	vars := `{"currency":"USD","labels":{"support":"us@orphyl.dev"}}`
	ovVars := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "eu-vars", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: template.DefaultParameterKindID, ID: "vars", Version: "1.0.0"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"currency":"EUR"}`),
		},
	}
	ovSlots := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "eu-slots", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: template.DefaultKindID, ID: "tmpl", Version: "1.0.0"},
			Scope:   engine.Scope{"region": "eu"},
			Changes: json.RawMessage(`{"slots":{"header":"EU Header"}}`),
		},
	}

	reg := engine.NewKindRegistry()
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: template.DefaultParameterKindID, Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:     json.RawMessage(`{"type":"object"}`),
			References: []engine.ReferenceRule{},
			Overrides: []engine.OverrideRule{
				{Path: "/currency", Operation: engine.OpReplaceScalar},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(template.TemplateKind(template.KindOptions{ParameterKind: template.DefaultParameterKindID})); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	_, _ = store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: template.DefaultParameterKindID,
		Metadata: engine.Metadata{ID: "vars", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(vars),
	})
	tmplDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: template.DefaultKindID,
		Metadata: engine.Metadata{ID: "tmpl", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "template_vars", "id": "vars", "version": "1.0.0"},
			"format": "plain",
			"slots": {"header": "Base Header"},
			"parts": {
				"banner": "{{ bannerize(slot('header')) }}",
				"details": "{{ param('/currency') }}|{{ param('/labels') == null ? 'nil' : 'ok' }}"
			}
		}`),
	}
	if _, err := store.Put(tmplDef); err != nil {
		t.Fatal(err)
	}

	resolved, err := engine.NewResolver(reg, store).Resolve(tmplDef.Ref(), engine.Scope{"region": "eu"}, []engine.Overlay{ovVars, ovSlots})
	if err != nil {
		t.Fatal(err)
	}

	renderer := template.NewRenderer()
	if err := renderer.RegisterFunc("slot", func(args []any) (any, error) { return "", nil }); !engine.HasCode(err, template.CodeTemplateInvalid) {
		t.Fatalf("expected %s registering reserved 'slot' func, got %v", template.CodeTemplateInvalid, err)
	}
	if err := renderer.RegisterFunc("lower", func(args []any) (any, error) { return "", nil }); !engine.HasCode(err, template.CodeTemplateInvalid) {
		t.Fatalf("expected %s overriding builtin func, got %v", template.CodeTemplateInvalid, err)
	}
	if err := renderer.RegisterFunc("bannerize", func(args []any) (any, error) {
		s, _ := args[0].(string)
		return "== " + s + " ==", nil
	}); err != nil {
		t.Fatal(err)
	}

	ct, err := renderer.Compile(resolved)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ct.RenderMap(map[string]any{"unused": 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Parts["banner"] != "== EU Header ==" || res.Parts["details"] != "EUR|ok" {
		t.Fatalf("unexpected overlaid parts: %#v", res.Parts)
	}
	if res.SlotProvenance["/spec/slots/header"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay slot provenance, got %+v", res.SlotProvenance)
	}
	if res.ParameterProvenance["/spec/currency"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay param provenance for /spec/currency, got %+v", res.ParameterProvenance)
	}
	if res.ParameterProvenance["/spec/labels/support"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base descendant param provenance for /spec/labels/support, got %+v", res.ParameterProvenance)
	}

	// Verify whole-object param provenance when touching /labels via expr has_param/get
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				r, err := ct.RenderMap(map[string]any{"x": i})
				if err != nil || r.Parts["banner"] != "== EU Header ==" {
					t.Errorf("concurrent RenderMap failed: %v %#v", err, r.Parts)
				}
			}
		}()
	}
	wg.Wait()
}

func TestTemplateValidationAndRuntimeErrors(t *testing.T) {
	t.Run("spec syntax and validation errors", func(t *testing.T) {
		cases := []struct {
			name string
			spec template.TemplateSpec
			code string
		}{
			{
				name: "bad format",
				spec: template.TemplateSpec{Format: "xml", Body: "hi"},
				code: template.CodeTemplateInvalid,
			},
			{
				name: "empty body and nil parts",
				spec: template.TemplateSpec{},
				code: template.CodeTemplateInvalid,
			},
			{
				name: "unclosed delimiter",
				spec: template.TemplateSpec{Body: "hello {{ input('/a')"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "unclosed comment",
				spec: template.TemplateSpec{Body: "hello {{!-- oops"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "empty tag",
				spec: template.TemplateSpec{Body: "hello {{   }}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "raw control tag",
				spec: template.TemplateSpec{Body: "{{{#if true}}}x{{/if}}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "mismatched closing tag",
				spec: template.TemplateSpec{Body: "{{#if true}}x{{/each}}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "trailing garbage on /if",
				spec: template.TemplateSpec{Body: "{{#if true}}x{{/if extra}}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "trailing garbage on /each",
				spec: template.TemplateSpec{Body: "{{#each input('/a')}}x{{/each extra}}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "duplicate else",
				spec: template.TemplateSpec{Body: "{{#if true}}a{{#else}}b{{#else}}c{{/if}}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "elseif after else",
				spec: template.TemplateSpec{Body: "{{#if true}}a{{#else}}b{{#elseif true}}c{{/if}}"},
				code: template.CodeTemplateSyntax,
			},
			{
				name: "undefined slot",
				spec: template.TemplateSpec{Body: "{{@slot missing}}"},
				code: template.CodeTemplateSlotNotFound,
			},
			{
				name: "param pointer without parameters ref",
				spec: template.TemplateSpec{Body: "{{ param('/x') }}"},
				code: template.CodeTemplateInvalid,
			},
		}
		for _, tc := range cases {
			err := template.ValidateSpec("template_spec/bad@1.0.0", tc.spec)
			if !engine.HasCode(err, tc.code) {
				t.Fatalf("%s: expected code %s, got %v", tc.name, tc.code, err)
			}
		}
	})

	t.Run("missing param at Validate and runtime type mismatches", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := template.RegisterDefaultKinds(reg); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)
		_, _ = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: template.DefaultParameterKindID,
			Metadata: engine.Metadata{ID: "vars", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"ok":"yes"}`),
		})
		badParamDef := engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: template.DefaultKindID,
			Metadata: engine.Metadata{ID: "badparam", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec: json.RawMessage(`{
				"parameters": {"kind": "template_vars", "id": "vars", "version": "1.0.0"},
				"body": "{{ param('/missing') }}"
			}`),
		}
		if _, err := store.Put(badParamDef); err != nil {
			t.Fatal(err)
		}
		resBad, err := engine.NewResolver(reg, store).Resolve(badParamDef.Ref(), engine.Scope{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := template.Validate(resBad); !engine.HasCode(err, template.CodeTemplateParamNotFound) {
			t.Fatalf("expected %s, got %v", template.CodeTemplateParamNotFound, err)
		}

		_, ctNonBool := setupPacklessTemplate(t, "", `{"body":"{{#if 'not-bool'}}x{{/if}}"}`)
		if _, err := ctNonBool.RenderMap(map[string]any{}); !engine.HasCode(err, template.CodeTemplateTypeMismatch) {
			t.Fatalf("expected %s on non-boolean #if, got %v", template.CodeTemplateTypeMismatch, err)
		}

		_, ctNonArr := setupPacklessTemplate(t, "", `{"body":"{{#each input('/items')}}{{ item('') }}{{/each}}"}`)
		if _, err := ctNonArr.Render(json.RawMessage(`{"items":123}`)); !engine.HasCode(err, template.CodeTemplateTypeMismatch) {
			t.Fatalf("expected %s on non-array #each, got %v", template.CodeTemplateTypeMismatch, err)
		}

		_, ctObjInterp := setupPacklessTemplate(t, "", `{"body":"{{ input('/obj') }}"}`)
		if _, err := ctObjInterp.Render(json.RawMessage(`{"obj":{"a":1}}`)); !engine.HasCode(err, template.CodeTemplateTypeMismatch) {
			t.Fatalf("expected %s on non-scalar interpolation, got %v", template.CodeTemplateTypeMismatch, err)
		}

		_, ctDynSlot := setupPacklessTemplate(t, "", `{"body":"{{ slot(input('/slotName')) }}"}`)
		if _, err := ctDynSlot.Render(json.RawMessage(`{"slotName":"nope"}`)); !engine.HasCode(err, template.CodeTemplateSlotNotFound) {
			t.Fatalf("expected %s on missing dynamic slot(), got %v", template.CodeTemplateSlotNotFound, err)
		}
	})
}

func TestTemplateLimits(t *testing.T) {
	rend := template.NewRenderer()
	if err := rend.SetLimits(template.Limits{
		MaxOutputBytes:    12,
		MaxLoopIterations: 3,
		MaxBlockDepth:     2,
		ExprLimits:        expr.Limits{MaxEvalSteps: 3},
	}); err != nil {
		t.Fatal(err)
	}

	reg := engine.NewKindRegistry()
	if err := template.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	resolveTmpl := func(id, specJSON string) engine.ResolvedGraph {
		def := engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       template.DefaultKindID,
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

	deepGraph := resolveTmpl("deep_blocks", `{"body":"{{#if true}}{{#if true}}{{#if true}}ok{{/if}}{{/if}}{{/if}}"}`)
	if err := rend.Validate(deepGraph); !engine.HasCode(err, template.CodeTemplateLimitExceeded) {
		t.Fatalf("expected %s for MaxBlockDepth, got %v", template.CodeTemplateLimitExceeded, err)
	}

	loopGraph := resolveTmpl("loop_cap", `{"body":"{{#each input('/a')}}{{#each item('/b')}}x{{/each}}{{/each}}"}`)
	if _, err := rend.Render(loopGraph, json.RawMessage(`{"a":[{"b":[1,2]},{"b":[3,4]}]}`)); !engine.HasCode(err, template.CodeTemplateLimitExceeded) {
		t.Fatalf("expected %s for MaxLoopIterations, got %v", template.CodeTemplateLimitExceeded, err)
	}

	outGraph := resolveTmpl("out_cap", `{"parts":{"p1":"1234567","p2":"8901234"}}`)
	if _, err := rend.Render(outGraph, json.RawMessage(`{}`)); !engine.HasCode(err, template.CodeTemplateLimitExceeded) {
		t.Fatalf("expected %s for MaxOutputBytes across parts, got %v", template.CodeTemplateLimitExceeded, err)
	}

	exprGraph := resolveTmpl("expr_cap", `{"body":"{{ 1 + 2 + 3 }}"}`)
	if _, err := rend.Render(exprGraph, json.RawMessage(`{}`)); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for ExprLimits.MaxEvalSteps, got %v", expr.CodeExprLimitExceeded, err)
	}
}
