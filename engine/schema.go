package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// CompiledSchema wraps a compiled JSON Schema for validating Definition specs.
type CompiledSchema struct {
	schema *jsonschema.Schema
}

type blockingURLLoader struct {
	blockedURL string
}

func (l *blockingURLLoader) Load(url string) (any, error) {
	if l.blockedURL == "" {
		l.blockedURL = url
	}
	return nil, newError(
		CodeSchemaExternalRefBlocked,
		"",
		url,
		fmt.Sprintf("external schema $ref %q is blocked; Kind schemas must be self-contained", url),
	)
}

// CompileSchema compiles a Kind's JSON Schema (defaulting to Draft 2020-12)
// with all external $ref resolution blocked.
func CompileSchema(kindID, kindVersion string, rawSchema json.RawMessage) (*CompiledSchema, error) {
	artifact := fmt.Sprintf("Kind/%s@%s", kindID, kindVersion)
	if len(bytes.TrimSpace(rawSchema)) == 0 {
		return nil, newError(CodeSchemaInvalid, artifact, "/spec/schema", "schema is required")
	}

	schemaDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(rawSchema))
	if err != nil {
		return nil, wrapError(CodeSchemaInvalid, artifact, "/spec/schema", "invalid schema JSON", err)
	}
	if _, ok := schemaDoc.(map[string]any); !ok {
		return nil, newError(CodeSchemaInvalid, artifact, "/spec/schema", "schema must be a JSON object")
	}

	loader := &blockingURLLoader{}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(loader)

	resourceURL := fmt.Sprintf("mem://kind/%s/%s.json", kindID, kindVersion)
	if err := compiler.AddResource(resourceURL, schemaDoc); err != nil {
		return nil, wrapError(CodeSchemaInvalid, artifact, "/spec/schema", "failed to register schema resource", err)
	}

	sch, err := compiler.Compile(resourceURL)
	if err != nil {
		if loader.blockedURL != "" {
			return nil, wrapError(
				CodeSchemaExternalRefBlocked,
				artifact,
				loader.blockedURL,
				fmt.Sprintf("external schema $ref %q is blocked; Kind schemas must be self-contained", loader.blockedURL),
				err,
			)
		}
		return nil, wrapError(CodeSchemaInvalid, artifact, "/spec/schema", fmt.Sprintf("failed to compile JSON schema: %v", err), err)
	}

	return &CompiledSchema{schema: sch}, nil
}

// Validate validates a Definition spec against the compiled Kind schema.
func (cs *CompiledSchema) Validate(artifact string, spec json.RawMessage) error {
	if len(bytes.TrimSpace(spec)) == 0 {
		return newError(CodeSchemaValidationFailed, artifact, "/spec", "spec is required")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(spec))
	if err != nil {
		return wrapError(CodeSchemaValidationFailed, artifact, "/spec", "invalid spec JSON", err)
	}
	if err := cs.schema.Validate(doc); err != nil {
		return wrapError(CodeSchemaValidationFailed, artifact, "/spec", err.Error(), err)
	}
	return nil
}

// ValidateAll validates a Definition spec against the compiled Kind schema and returns
// every leaf schema violation as structured *Error values sorted deterministically.
func (cs *CompiledSchema) ValidateAll(artifact string, spec json.RawMessage) []*Error {
	if len(bytes.TrimSpace(spec)) == 0 {
		return []*Error{newError(CodeSchemaValidationFailed, artifact, "/spec", "spec is required")}
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(spec))
	if err != nil {
		return []*Error{wrapError(CodeSchemaValidationFailed, artifact, "/spec", "invalid spec JSON", err)}
	}
	if err := cs.schema.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			var out []*Error
			collectSchemaLeaves(artifact, ve, &out)
			if len(out) > 0 {
				sort.Slice(out, func(i, j int) bool {
					if out[i].Path != out[j].Path {
						return out[i].Path < out[j].Path
					}
					return out[i].Message < out[j].Message
				})
				return out
			}
		}
		return []*Error{wrapError(CodeSchemaValidationFailed, artifact, "/spec", err.Error(), err)}
	}
	return nil
}

func collectSchemaLeaves(artifact string, ve *jsonschema.ValidationError, out *[]*Error) {
	if ve == nil {
		return
	}
	if len(ve.Causes) == 0 {
		ptr := "/spec" + FormatPointer(ve.InstanceLocation...)
		msg := ve.Error()
		if bo := ve.BasicOutput(); bo != nil && bo.Error != nil && bo.Error.String() != "" {
			msg = bo.Error.String()
		}
		*out = append(*out, wrapError(CodeSchemaValidationFailed, artifact, ptr, msg, ve))
		return
	}
	for _, cause := range ve.Causes {
		collectSchemaLeaves(artifact, cause, out)
	}
}
