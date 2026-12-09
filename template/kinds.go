package template

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// TemplateKind constructs a Draft 2020-12 Kind for versioned templates.
// Host applications running without packs can configure ParameterKind to link
// against any host-defined parameter Kind (or leave it empty for standalone templates).
func TemplateKind(opts KindOptions) engine.Kind {
	kindID := opts.KindID
	if kindID == "" {
		kindID = DefaultKindID
	}
	version := opts.Version
	if version == "" {
		version = DefaultKindVersion
	}

	var paramKindSchema any = map[string]any{"type": "string"}
	if opts.ParameterKind != "" {
		paramKindSchema = map[string]any{"const": opts.ParameterKind}
	}

	schemaObj := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"parameters": map[string]any{
				"type":     "object",
				"required": []string{"kind", "id", "version"},
				"properties": map[string]any{
					"kind":    paramKindSchema,
					"id":      map[string]any{"type": "string"},
					"version": map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
			"format": map[string]any{
				"type": "string",
				"enum": []string{FormatPlain, FormatHTML, FormatMarkdown, FormatJSON, FormatURL},
			},
			"slots": map[string]any{
				"type":                 "object",
				"additionalProperties": map[string]any{"type": "string"},
			},
			"body": map[string]any{
				"type":      "string",
				"minLength": 1,
			},
			"parts": map[string]any{
				"type":                 "object",
				"minProperties":        1,
				"additionalProperties": map[string]any{"type": "string"},
			},
		},
		"anyOf": []any{
			map[string]any{"required": []string{"body"}},
			map[string]any{"required": []string{"parts"}},
		},
		"additionalProperties": false,
	}

	rawSchema, _ := engine.CanonicalMarshal(schemaObj)

	var refs []engine.ReferenceRule
	if opts.ParameterKind != "" {
		refs = []engine.ReferenceRule{
			{
				Path:       "/parameters",
				TargetKind: opts.ParameterKind,
				Required:   opts.ParameterRequired,
			},
		}
	} else {
		refs = []engine.ReferenceRule{}
	}

	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata: engine.Metadata{
			ID:      kindID,
			Version: version,
		},
		Spec: engine.KindSpec{
			Schema:     json.RawMessage(rawSchema),
			References: refs,
			Overrides: []engine.OverrideRule{
				{
					Path:                 "/slots",
					Operation:            engine.OpMapEntryAddOrReplace,
					AdditionalProperties: true,
				},
			},
		},
	}
}

// DefaultParameterKind returns the minimal domain-neutral parameter Kind
// (`template_vars@1.0.0`) paired with DefaultKindID when using RegisterDefaultKinds.
func DefaultParameterKind() engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata: engine.Metadata{
			ID:      DefaultParameterKindID,
			Version: DefaultKindVersion,
		},
		Spec: engine.KindSpec{
			Schema:     json.RawMessage(`{"type":"object"}`),
			References: []engine.ReferenceRule{},
			Overrides:  []engine.OverrideRule{},
		},
	}
}

// RegisterDefaultKinds registers both template_vars@1.0.0 and template_spec@1.0.0
// into reg for packless / code-first Go usage.
func RegisterDefaultKinds(reg *engine.KindRegistry) error {
	if reg == nil {
		return newError(CodeTemplateInvalid, "", "", "kind registry is required")
	}
	if err := reg.Register(DefaultParameterKind()); err != nil {
		return err
	}
	return reg.Register(TemplateKind(KindOptions{
		KindID:        DefaultKindID,
		Version:       DefaultKindVersion,
		ParameterKind: DefaultParameterKindID,
	}))
}
