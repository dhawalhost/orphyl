package template

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

func FuzzParseAndRenderTemplate(f *testing.F) {
	seeds := []string{
		"Hello world",
		"Hello {{ input('/name') }}!",
		"Raw {{{ input('/html') }}}",
		"{{@slot greeting}} {{ param('/brand') }}",
		"{{- trim(input('/name')) -}}",
		"{{! ignored comment }}ok",
		"{{#if has_param('/banner')}}<b>{{ param('/banner') }}</b>{{#elseif input('/vip')}}<i>VIP</i>{{#else}}std{{/if}}",
		"{{#each input('/items')}}{{ item('/sku') }};{{#else}}empty{{/each}}",
		"{{#if input('/vip')}}unclosed",
		"{{/if}}",
		"{{#each input('/items')}}{{#if item('/ok')}}x{{/each}}{{/if}}",
		"{{ input('/missing') }}",
		"{{@slot missing_slot}}",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	lim := Limits{
		MaxOutputBytes:    8192,
		MaxLoopIterations: 256,
		MaxBlockDepth:     16,
		ExprLimits: expr.Limits{
			MaxSourceBytes: 2048,
			MaxASTDepth:    24,
			MaxASTNodes:    256,
			MaxEvalSteps:   1000,
			MaxStringBytes: 4096,
		},
	}

	formats := []string{FormatPlain, FormatHTML, FormatMarkdown, FormatJSON, FormatURL}
	inputJSON := json.RawMessage(`{"name":"<b>Ada</b>","html":"<em>ok</em>","vip":true,"items":[{"sku":"a","ok":true},{"sku":"b","ok":false}]}`)

	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 4096 {
			return
		}

		// Direct parser fuzzing across all raw syntax inputs.
		_, _ = parseTemplateString("template_spec/fuzz@1.0.0", "/spec/body", src, lim)

		// Full Compile + Render determinism fuzzing across output formats.
		format := FormatPlain
		if len(src) > 0 {
			format = formats[int(src[0])%len(formats)]
		}

		specObj := map[string]any{
			"parameters": map[string]any{
				"kind":    "vars",
				"id":      "default",
				"version": "1.0.0",
			},
			"format": format,
			"slots": map[string]string{
				"greeting": "Hello",
			},
			"body": src,
		}
		specRaw, err := json.Marshal(specObj)
		if err != nil {
			t.Fatalf("marshal spec: %v", err)
		}

		paramRaw := json.RawMessage(`{"brand":"Orphyl","banner":"Notice"}`)
		tmplRef := engine.Reference{Kind: DefaultKindID, ID: "fuzz", Version: "1.0.0"}
		paramRef := engine.Reference{Kind: "vars", ID: "default", Version: "1.0.0"}

		graph := engine.ResolvedGraph{
			Root:         tmplRef,
			Dependencies: []engine.Reference{paramRef},
			Definitions: map[string]engine.ResolvedDefinition{
				tmplRef.String(): {
					Definition: engine.Definition{
						APIVersion: engine.APIVersionV1,
						Kind:       DefaultKindID,
						Metadata:   engine.Metadata{ID: "fuzz", Version: "1.0.0", KindVersion: "1.0.0"},
						Spec:       specRaw,
					},
					KindVersion: "1.0.0",
					Provenance:  map[string]engine.Provenance{"/spec/slots/greeting": {Source: engine.ProvenanceSourceBase, Definition: tmplRef.String()}},
				},
				paramRef.String(): {
					Definition: engine.Definition{
						APIVersion: engine.APIVersionV1,
						Kind:       "vars",
						Metadata:   engine.Metadata{ID: "default", Version: "1.0.0", KindVersion: "1.0.0"},
						Spec:       paramRaw,
					},
					KindVersion: "1.0.0",
					Provenance:  map[string]engine.Provenance{"/spec/brand": {Source: engine.ProvenanceSourceBase, Definition: paramRef.String()}},
				},
			},
		}

		r := NewRenderer()
		if err := r.SetLimits(lim); err != nil {
			t.Fatalf("SetLimits: %v", err)
		}

		ct, err := r.Compile(graph)
		if err != nil {
			return
		}

		res1, err1 := ct.Render(inputJSON)
		res2, err2 := ct.Render(inputJSON)
		if (err1 != nil) != (err2 != nil) {
			t.Fatalf("nondeterministic render error for %q: %v vs %v", src, err1, err2)
		}
		if err1 != nil {
			if err1.Error() != err2.Error() {
				t.Fatalf("nondeterministic render error text: %q vs %q", err1.Error(), err2.Error())
			}
			return
		}
		if res1.Rendered != res2.Rendered {
			t.Fatalf("nondeterministic rendered output for %q: %q vs %q", src, res1.Rendered, res2.Rendered)
		}
	})
}
