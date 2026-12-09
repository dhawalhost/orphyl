package ui

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// UIKind constructs a Draft 2020-12 Kind for versioned Dynamic UI specifications.
// Host applications can customize KindID, Version, ParameterKind, or ParameterRequired.
func UIKind(opts KindOptions) engine.Kind {
	kindID := opts.KindID
	if kindID == "" {
		kindID = DefaultKindID
	}
	version := opts.Version
	if version == "" {
		version = DefaultKindVersion
	}

	var paramKindSchema any = map[string]any{"type": "string", "minLength": 1}
	if opts.ParameterKind != "" {
		paramKindSchema = map[string]any{"const": opts.ParameterKind}
	}

	sectionSchema := map[string]any{
		"type":     "object",
		"required": []string{"id"},
		"properties": map[string]any{
			"id":          map[string]any{"type": "string", "minLength": 1},
			"title":       map[string]any{"type": "string"},
			"labelKey":    map[string]any{"type": "string", "minLength": 1},
			"description": map[string]any{"type": "string"},
			"order":       map[string]any{"type": "integer"},
			"collapsible": map[string]any{"type": "boolean"},
			"collapsed":   map[string]any{"type": "boolean"},
			"visibleWhen": map[string]any{"type": "string", "minLength": 1},
		},
		"additionalProperties": false,
	}

	optionSchema := map[string]any{
		"type":     "object",
		"required": []string{"value"},
		"properties": map[string]any{
			"value":        map[string]any{"not": map[string]any{"type": "null"}},
			"label":        map[string]any{"type": "string"},
			"labelKey":     map[string]any{"type": "string", "minLength": 1},
			"disabledWhen": map[string]any{"type": "string", "minLength": 1},
		},
		"additionalProperties": false,
	}

	ruleSchema := map[string]any{
		"type":     "object",
		"required": []string{"expr", "message"},
		"properties": map[string]any{
			"id":       map[string]any{"type": "string", "minLength": 1},
			"expr":     map[string]any{"type": "string", "minLength": 1},
			"message":  map[string]any{"type": "string", "minLength": 1},
			"severity": map[string]any{"type": "string", "enum": []string{SeverityError, SeverityWarning}},
		},
		"additionalProperties": false,
	}

	fieldSchema := map[string]any{
		"type":     "object",
		"required": []string{"id", "type"},
		"properties": map[string]any{
			"id":   map[string]any{"type": "string", "minLength": 1},
			"name": map[string]any{"type": "string", "minLength": 1},
			"type": map[string]any{
				"type": "string",
				"enum": []string{
					FieldText, FieldTextarea, FieldNumber, FieldInteger,
					FieldBoolean, FieldSelect, FieldMultiselect, FieldDate,
					FieldEmail, FieldPassword, FieldHidden, FieldDisplay,
				},
			},
			"section":      map[string]any{"type": "string", "minLength": 1},
			"order":        map[string]any{"type": "integer"},
			"width":        map[string]any{"type": "string", "enum": []string{WidthFull, WidthHalf, WidthThird, WidthQuarter}},
			"label":        map[string]any{"type": "string"},
			"labelKey":     map[string]any{"type": "string", "minLength": 1},
			"placeholder":  map[string]any{"type": "string"},
			"helpText":     map[string]any{"type": "string"},
			"defaultValue": map[string]any{"not": map[string]any{"type": "null"}},
			"defaultExpr":  map[string]any{"type": "string", "minLength": 1},
			"valueExpr":    map[string]any{"type": "string", "minLength": 1},
			"visibleWhen":  map[string]any{"type": "string", "minLength": 1},
			"disabledWhen": map[string]any{"type": "string", "minLength": 1},
			"readOnlyWhen": map[string]any{"type": "string", "minLength": 1},
			"required":     map[string]any{"type": "boolean"},
			"requiredWhen": map[string]any{"type": "string", "minLength": 1},
			"options":      map[string]any{"type": "array", "items": optionSchema},
			"optionsParam": map[string]any{"type": "string", "minLength": 1},
			"min":          map[string]any{"type": "number"},
			"max":          map[string]any{"type": "number"},
			"minParam":     map[string]any{"type": "string", "minLength": 1},
			"maxParam":     map[string]any{"type": "string", "minLength": 1},
			"minLength":    map[string]any{"type": "integer", "minimum": 0},
			"maxLength":    map[string]any{"type": "integer", "minimum": 0},
			"pattern":      map[string]any{"type": "string", "minLength": 1},
			"rules":        map[string]any{"type": "array", "items": ruleSchema},
		},
		"additionalProperties": false,
	}

	actionSchema := map[string]any{
		"type":     "object",
		"required": []string{"id", "kind"},
		"properties": map[string]any{
			"id":                 map[string]any{"type": "string", "minLength": 1},
			"kind":               map[string]any{"type": "string", "enum": []string{ActionSubmit, ActionButton, ActionReset, ActionLink}},
			"label":              map[string]any{"type": "string"},
			"labelKey":           map[string]any{"type": "string", "minLength": 1},
			"variant":            map[string]any{"type": "string", "enum": []string{VariantPrimary, VariantSecondary, VariantDanger, VariantGhost}},
			"order":              map[string]any{"type": "integer"},
			"visibleWhen":        map[string]any{"type": "string", "minLength": 1},
			"disabledWhen":       map[string]any{"type": "string", "minLength": 1},
			"disableWhenInvalid": map[string]any{"type": "boolean"},
			"href":               map[string]any{"type": "string", "minLength": 1},
		},
		"additionalProperties": false,
	}

	schemaObj := map[string]any{
		"type":     "object",
		"required": []string{"title", "fields"},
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
			"title":       map[string]any{"type": "string", "minLength": 1},
			"description": map[string]any{"type": "string"},
			"layout":      map[string]any{"type": "string", "enum": []string{LayoutForm, LayoutDetail, LayoutWizard}},
			"labels": map[string]any{
				"type":                 "object",
				"additionalProperties": map[string]any{"type": "string"},
			},
			"sections": map[string]any{"type": "array", "items": sectionSchema},
			"fields":   map[string]any{"type": "array", "minItems": 1, "items": fieldSchema},
			"actions":  map[string]any{"type": "array", "items": actionSchema},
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
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/sections/*/id"},
				{Type: engine.ConstraintUniqueBy, Path: "/fields/*/id"},
				{Type: engine.ConstraintUniqueBy, Path: "/actions/*/id"},
			},
			Overrides: []engine.OverrideRule{
				{Path: "/title", Operation: engine.OpReplaceScalar},
				{Path: "/description", Operation: engine.OpReplaceScalar},
				{Path: "/labels", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true},
				{Path: "/sections", Operation: engine.OpArrayEntryUpsert, KeyField: "id", AllowRemove: true},
				{Path: "/fields", Operation: engine.OpArrayEntryUpsert, KeyField: "id", AllowRemove: true},
				{Path: "/actions", Operation: engine.OpArrayEntryUpsert, KeyField: "id", AllowRemove: true},
			},
		},
	}
}

// DefaultParameterKind returns the minimal domain-neutral parameter Kind
// (`ui_config@1.0.0`) paired with DefaultKindID when using RegisterDefaultKinds.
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

// RegisterDefaultKinds registers both ui_config@1.0.0 and ui_spec@1.0.0
// into reg for packless / code-first Go usage.
func RegisterDefaultKinds(reg *engine.KindRegistry) error {
	if reg == nil {
		return newError(CodeUIInvalid, "", "", "kind registry is required")
	}
	if err := reg.Register(DefaultParameterKind()); err != nil {
		return err
	}
	return reg.Register(UIKind(KindOptions{
		KindID:        DefaultKindID,
		Version:       DefaultKindVersion,
		ParameterKind: DefaultParameterKindID,
	}))
}
