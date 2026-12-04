package decision

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// DecisionTableKind constructs a Draft 2020-12 Kind for decision tables.
// Host applications running without packs can configure ParameterKind to link
// against any host-defined parameter Kind (or leave it empty for standalone tables).
func DecisionTableKind(opts KindOptions) engine.Kind {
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

	compareOps := []string{
		OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte,
		OpIn, OpNotIn, OpContains, OpNotContains,
		OpStartsWith, OpEndsWith, OpMatches, OpNotMatches,
	}
	compareOps = append(compareOps, opts.CustomOperators...)

	unaryOps := []string{OpExists, OpNotExists}
	unaryOps = append(unaryOps, opts.CustomUnaryOperators...)

	compareOpSchema := map[string]any{"type": "string", "enum": compareOps}
	unaryOpSchema := map[string]any{"type": "string", "enum": unaryOps}
	if opts.AllowCustomOperators {
		compareOpSchema = map[string]any{"type": "string", "minLength": 1}
		unaryOpSchema = map[string]any{"type": "string", "minLength": 1}
	}

	schemaObj := map[string]any{
		"type":     "object",
		"required": []string{"hitPolicy", "rules"},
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
			"hitPolicy": map[string]any{
				"type": "string",
				"enum": []string{HitPolicyFirst, HitPolicyUnique, HitPolicyCollect, HitPolicyPriority},
			},
			"rules": map[string]any{
				"type":     "array",
				"minItems": 1,
				"items": map[string]any{
					"type":     "object",
					"required": []string{"id", "when", "output"},
					"properties": map[string]any{
						"id":          map[string]any{"type": "string", "minLength": 1},
						"description": map[string]any{"type": "string"},
						"priority":    map[string]any{"type": "integer"},
						"when":        map[string]any{"$ref": "#/$defs/conditionNode"},
						"output":      map[string]any{"type": "object", "minProperties": 1},
					},
					"additionalProperties": false,
				},
			},
			"defaultOutput": map[string]any{
				"type":          "object",
				"minProperties": 1,
			},
		},
		"additionalProperties": false,
		"$defs": map[string]any{
			"conditionNode": map[string]any{
				"oneOf": []any{
					map[string]any{
						"type":     "object",
						"required": []string{"all"},
						"properties": map[string]any{
							"all": map[string]any{
								"type":     "array",
								"minItems": 1,
								"items":    map[string]any{"$ref": "#/$defs/conditionNode"},
							},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"any"},
						"properties": map[string]any{
							"any": map[string]any{
								"type":     "array",
								"minItems": 1,
								"items":    map[string]any{"$ref": "#/$defs/conditionNode"},
							},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"not"},
						"properties": map[string]any{
							"not": map[string]any{"$ref": "#/$defs/conditionNode"},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"expr"},
						"properties": map[string]any{
							"expr": map[string]any{"type": "string", "minLength": 1},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"field", "op", "value"},
						"properties": map[string]any{
							"field": map[string]any{"type": "string", "minLength": 1},
							"op":    compareOpSchema,
							"value": map[string]any{},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"field", "op", "param"},
						"properties": map[string]any{
							"field": map[string]any{"type": "string", "minLength": 1},
							"op":    compareOpSchema,
							"param": map[string]any{"type": "string", "minLength": 1},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"field", "op", "inputField"},
						"properties": map[string]any{
							"field":      map[string]any{"type": "string", "minLength": 1},
							"op":         compareOpSchema,
							"inputField": map[string]any{"type": "string", "minLength": 1},
						},
						"additionalProperties": false,
					},
					map[string]any{
						"type":     "object",
						"required": []string{"field", "op"},
						"properties": map[string]any{
							"field": map[string]any{"type": "string", "minLength": 1},
							"op":    unaryOpSchema,
						},
						"additionalProperties": false,
					},
				},
			},
		},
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
			Overrides:  []engine.OverrideRule{},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/rules/*/id"},
			},
		},
	}
}

// DefaultThresholdProfileKind returns the standard domain-neutral parameter Kind
// (`threshold_profile@1.0.0`) paired with DefaultKindID when using RegisterDefaultKinds.
func DefaultThresholdProfileKind() engine.Kind {
	minAmount := 100.0
	maxAmount := 10000.0
	minRisk := 10.0
	maxRisk := 90.0

	schema := `{
		"type": "object",
		"required": ["max_auto_approve_amount", "max_risk_score", "allowed_regions"],
		"properties": {
			"max_auto_approve_amount": { "type": "number", "minimum": 0 },
			"max_risk_score": { "type": "number", "minimum": 0, "maximum": 100 },
			"allowed_regions": {
				"type": "array",
				"minItems": 1,
				"items": { "type": "string", "minLength": 1 }
			}
		},
		"additionalProperties": false
	}`

	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata: engine.Metadata{
			ID:      DefaultParameterKindID,
			Version: DefaultKindVersion,
		},
		Spec: engine.KindSpec{
			Schema:     json.RawMessage(schema),
			References: []engine.ReferenceRule{},
			Overrides: []engine.OverrideRule{
				{
					Path:      "/max_auto_approve_amount",
					Operation: engine.OpReplaceScalar,
					Min:       &minAmount,
					Max:       &maxAmount,
				},
				{
					Path:      "/max_risk_score",
					Operation: engine.OpReplaceScalar,
					Min:       &minRisk,
					Max:       &maxRisk,
				},
			},
		},
	}
}

// RegisterDefaultKinds registers both threshold_profile@1.0.0 and decision_table@1.0.0
// into reg for packless / code-first Go usage.
func RegisterDefaultKinds(reg *engine.KindRegistry) error {
	if reg == nil {
		return newError(CodeDecisionInvalid, "", "", "kind registry is required")
	}
	if err := reg.Register(DefaultThresholdProfileKind()); err != nil {
		return err
	}
	return reg.Register(DecisionTableKind(KindOptions{
		KindID:        DefaultKindID,
		Version:       DefaultKindVersion,
		ParameterKind: DefaultParameterKindID,
	}))
}
