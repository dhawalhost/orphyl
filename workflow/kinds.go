package workflow

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
)

func refSchema(kind string) map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []string{"kind", "id", "version"},
		"properties": map[string]any{
			"kind":    map[string]any{"const": kind},
			"id":      map[string]any{"type": "string", "minLength": 1},
			"version": map[string]any{"type": "string", "minLength": 1},
		},
		"additionalProperties": false,
	}
}

// WorkflowKind constructs a Draft 2020-12 Kind for declarative workflow DAGs.
// Host applications can override KindID, Version, ParameterKind, or child node Kinds.
func WorkflowKind(opts KindOptions) engine.Kind {
	kindID := opts.KindID
	if kindID == "" {
		kindID = DefaultKindID
	}
	version := opts.Version
	if version == "" {
		version = DefaultKindVersion
	}
	decisionKind := opts.DecisionKind
	if decisionKind == "" {
		decisionKind = decision.DefaultKindID
	}
	transformKind := opts.TransformKind
	if transformKind == "" {
		transformKind = transform.DefaultKindID
	}
	templateKind := opts.TemplateKind
	if templateKind == "" {
		templateKind = template.DefaultKindID
	}

	var paramKindSchema any = map[string]any{"type": "string", "minLength": 1}
	if opts.ParameterKind != "" {
		paramKindSchema = map[string]any{"const": opts.ParameterKind}
	}

	stepSchema := map[string]any{
		"type":     "object",
		"required": []string{"id", "type"},
		"properties": map[string]any{
			"id": map[string]any{
				"type":      "string",
				"minLength": 1,
			},
			"type": map[string]any{
				"type": "string",
				"enum": []string{StepDecision, StepTransform, StepTemplate, StepAction, StepSet},
			},
			"dependsOn": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "minLength": 1},
				"uniqueItems": true,
			},
			"when": map[string]any{
				"type":      "string",
				"minLength": 1,
			},
			"runOnSkippedDep": map[string]any{
				"type": "boolean",
			},
			"decisionRef":  refSchema(decisionKind),
			"transformRef": refSchema(transformKind),
			"templateRef":  refSchema(templateKind),
			"action": map[string]any{
				"type":      "string",
				"minLength": 1,
			},
			"inputExpr": map[string]any{
				"type":      "string",
				"minLength": 1,
			},
			"inputMap": map[string]any{
				"type": "object",
			},
			"set": map[string]any{
				"type":          "object",
				"minProperties": 1,
			},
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
					"id":      map[string]any{"type": "string", "minLength": 1},
					"version": map[string]any{"type": "string", "minLength": 1},
				},
				"additionalProperties": false,
			},
			"steps": map[string]any{
				"type":     "array",
				"minItems": 1,
				"items":    stepSchema,
			},
			"output": map[string]any{
				"type": "object",
			},
		},
		"additionalProperties": false,
	}

	rawSchema, _ := engine.CanonicalMarshal(schemaObj)

	refs := make([]engine.ReferenceRule, 0, 4)
	if opts.ParameterKind != "" {
		refs = append(refs, engine.ReferenceRule{
			Path:       "/parameters",
			TargetKind: opts.ParameterKind,
			Required:   opts.ParameterRequired,
		})
	}
	refs = append(refs,
		engine.ReferenceRule{
			Path:       "/steps/*/decisionRef",
			TargetKind: decisionKind,
			Required:   false,
		},
		engine.ReferenceRule{
			Path:       "/steps/*/transformRef",
			TargetKind: transformKind,
			Required:   false,
		},
		engine.ReferenceRule{
			Path:       "/steps/*/templateRef",
			TargetKind: templateKind,
			Required:   false,
		},
	)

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
			Constraints: []engine.ConstraintRule{
				{
					Type: engine.ConstraintUniqueBy,
					Path: "/steps/*/id",
				},
			},
			Overrides: []engine.OverrideRule{
				{
					Path:                 "/output",
					Operation:            engine.OpMapEntryAddOrReplace,
					AdditionalProperties: true,
					AllowObjectValues:    true,
				},
			},
		},
	}
}

// DefaultParameterKind returns the minimal domain-neutral parameter Kind
// (`workflow_config@1.0.0`) paired with DefaultKindID when using RegisterDefaultKinds.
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

// RegisterDefaultKinds registers workflow_config@1.0.0 and workflow_spec@1.0.0
// into reg for packless / code-first Go usage.
func RegisterDefaultKinds(reg *engine.KindRegistry) error {
	if reg == nil {
		return newError(CodeWorkflowInvalid, "", "", "kind registry is required")
	}
	if err := reg.Register(DefaultParameterKind()); err != nil {
		return err
	}
	return reg.Register(WorkflowKind(KindOptions{
		KindID:        DefaultKindID,
		Version:       DefaultKindVersion,
		ParameterKind: DefaultParameterKindID,
	}))
}

// RegisterAllDefaultKinds registers the default decision, transform, template, and workflow
// kinds into reg so full multi-engine DAGs can be built without filesystem packs.
func RegisterAllDefaultKinds(reg *engine.KindRegistry) error {
	if reg == nil {
		return newError(CodeWorkflowInvalid, "", "", "kind registry is required")
	}
	if err := decision.RegisterDefaultKinds(reg); err != nil {
		return err
	}
	if err := transform.RegisterDefaultKinds(reg); err != nil {
		return err
	}
	if err := template.RegisterDefaultKinds(reg); err != nil {
		return err
	}
	return RegisterDefaultKinds(reg)
}
