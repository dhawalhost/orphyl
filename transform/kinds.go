package transform

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// PipelineKind constructs a Draft 2020-12 Kind for transform pipelines.
// Host applications running without packs can configure ParameterKind to link
// against any host-defined parameter Kind (or leave it empty for standalone pipelines).
func PipelineKind(opts KindOptions) engine.Kind {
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

	sourceSchema := map[string]any{
		"type": "string",
		"enum": []string{SourceInput, SourceOut},
	}

	copyBranch := map[string]any{
		"type":     "object",
		"required": []string{"id", "op", "from", "target"},
		"properties": map[string]any{
			"id":          map[string]any{"type": "string", "minLength": 1},
			"description": map[string]any{"type": "string"},
			"op":          map[string]any{"const": OpCopy},
			"when":        map[string]any{"type": "string", "minLength": 1},
			"source":      sourceSchema,
			"from":        map[string]any{"type": "string", "minLength": 1},
			"target":      map[string]any{"type": "string", "minLength": 1},
			"default":     map[string]any{},
			"required":    map[string]any{"type": "boolean"},
		},
		"additionalProperties": false,
	}

	setBranch := map[string]any{
		"type":     "object",
		"required": []string{"id", "op", "target"},
		"properties": map[string]any{
			"id":          map[string]any{"type": "string", "minLength": 1},
			"description": map[string]any{"type": "string"},
			"op":          map[string]any{"const": OpSet},
			"when":        map[string]any{"type": "string", "minLength": 1},
			"target":      map[string]any{"type": "string", "minLength": 1},
			"value":       map[string]any{},
			"param":       map[string]any{"type": "string", "minLength": 1},
			"expr":        map[string]any{"type": "string", "minLength": 1},
			"omitIfNull":  map[string]any{"type": "boolean"},
		},
		"oneOf": []any{
			map[string]any{"required": []string{"value"}},
			map[string]any{"required": []string{"param"}},
			map[string]any{"required": []string{"expr"}},
		},
		"additionalProperties": false,
	}

	removeBranch := map[string]any{
		"type":     "object",
		"required": []string{"id", "op", "target"},
		"properties": map[string]any{
			"id":          map[string]any{"type": "string", "minLength": 1},
			"description": map[string]any{"type": "string"},
			"op":          map[string]any{"const": OpRemove},
			"when":        map[string]any{"type": "string", "minLength": 1},
			"target":      map[string]any{"type": "string", "minLength": 1},
		},
		"additionalProperties": false,
	}

	projectBranch := map[string]any{
		"type":     "object",
		"required": []string{"id", "op", "template"},
		"properties": map[string]any{
			"id":          map[string]any{"type": "string", "minLength": 1},
			"description": map[string]any{"type": "string"},
			"op":          map[string]any{"const": OpProject},
			"when":        map[string]any{"type": "string", "minLength": 1},
			"target":      map[string]any{"type": "string"},
			"template":    map[string]any{"not": map[string]any{"type": "null"}},
		},
		"additionalProperties": false,
	}

	mapArrayBranch := map[string]any{
		"type":     "object",
		"required": []string{"id", "op", "from", "target"},
		"properties": map[string]any{
			"id":            map[string]any{"type": "string", "minLength": 1},
			"description":   map[string]any{"type": "string"},
			"op":            map[string]any{"const": OpMapArray},
			"when":          map[string]any{"type": "string", "minLength": 1},
			"source":        sourceSchema,
			"from":          map[string]any{"type": "string", "minLength": 1},
			"target":        map[string]any{"type": "string", "minLength": 1},
			"filter":        map[string]any{"type": "string", "minLength": 1},
			"itemExpr":      map[string]any{"type": "string", "minLength": 1},
			"itemTemplate":  map[string]any{"not": map[string]any{"type": "null"}},
			"omitIfMissing": map[string]any{"type": "boolean"},
		},
		"oneOf": []any{
			map[string]any{"required": []string{"itemExpr"}},
			map[string]any{"required": []string{"itemTemplate"}},
		},
		"additionalProperties": false,
	}

	schemaObj := map[string]any{
		"type":     "object",
		"required": []string{"steps"},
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
			"mode": map[string]any{
				"type": "string",
				"enum": []string{ModeBuild, ModePatch},
			},
			"steps": map[string]any{
				"type":     "array",
				"minItems": 1,
				"items": map[string]any{
					"oneOf": []any{
						copyBranch,
						setBranch,
						removeBranch,
						projectBranch,
						mapArrayBranch,
					},
				},
			},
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
					Path:        "/steps",
					Operation:   engine.OpArrayEntryUpsert,
					KeyField:    "id",
					AllowRemove: true,
				},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/steps/*/id"},
			},
		},
	}
}

// DefaultParameterKind returns the minimal domain-neutral parameter Kind
// (`mapping_config@1.0.0`) paired with DefaultKindID when using RegisterDefaultKinds.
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

// RegisterDefaultKinds registers both mapping_config@1.0.0 and transform_pipeline@1.0.0
// into reg for packless / code-first Go usage.
func RegisterDefaultKinds(reg *engine.KindRegistry) error {
	if reg == nil {
		return newError(CodeTransformInvalid, "", "", "kind registry is required")
	}
	if err := reg.Register(DefaultParameterKind()); err != nil {
		return err
	}
	return reg.Register(PipelineKind(KindOptions{
		KindID:        DefaultKindID,
		Version:       DefaultKindVersion,
		ParameterKind: DefaultParameterKindID,
	}))
}
