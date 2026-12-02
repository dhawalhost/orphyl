package engine

import (
	"fmt"
	"sort"
	"strings"
)

type registeredKind struct {
	kind     Kind
	compiled *CompiledSchema
}

// KindRegistry stores pack-defined Kind declarations indexed by (id, version).
type KindRegistry struct {
	entries map[string]registeredKind
}

// NewKindRegistry creates an empty KindRegistry.
func NewKindRegistry() *KindRegistry {
	return &KindRegistry{
		entries: make(map[string]registeredKind),
	}
}

func kindKey(kindID, version string) string {
	return kindID + "@" + version
}

// Register validates and registers a Kind declaration.
func (r *KindRegistry) Register(kind Kind) error {
	if kind.APIVersion != APIVersionV1 {
		return newError(CodeKindInvalid, kind.Ref().String(), "/apiVersion", fmt.Sprintf("unsupported apiVersion %q; expected %q", kind.APIVersion, APIVersionV1))
	}
	if kind.Kind != KindType {
		return newError(CodeKindInvalid, kind.Ref().String(), "/kind", fmt.Sprintf("expected kind %q, got %q", KindType, kind.Kind))
	}
	if strings.TrimSpace(kind.Metadata.ID) == "" {
		return newError(CodeKindInvalid, "", "/metadata/id", "kind metadata.id is required")
	}
	if strings.TrimSpace(kind.Metadata.Version) == "" {
		return newError(CodeKindInvalid, kind.Metadata.ID, "/metadata/version", "kind metadata.version is required")
	}
	if kind.Metadata.Version == "latest" {
		return newError(CodeKindInvalid, kind.Ref().String(), "/metadata/version", "kind version \"latest\" is not allowed")
	}
	if kind.Metadata.ID == KindType || kind.Metadata.ID == OverlayType {
		return newError(CodeKindInvalid, kind.Ref().String(), "/metadata/id", fmt.Sprintf("reserved kind id %q", kind.Metadata.ID))
	}

	key := kindKey(kind.Metadata.ID, kind.Metadata.Version)
	if _, exists := r.entries[key]; exists {
		return newError(CodeKindAlreadyExists, kind.Ref().String(), "", fmt.Sprintf("kind %s@%s is already registered", kind.Metadata.ID, kind.Metadata.Version))
	}

	compiled, err := CompileSchema(kind.Metadata.ID, kind.Metadata.Version, kind.Spec.Schema)
	if err != nil {
		return err
	}

	for i, rule := range kind.Spec.References {
		pathPrefix := fmt.Sprintf("/spec/references/%d", i)
		if err := validateReferenceRule(kind.Ref().String(), pathPrefix, rule); err != nil {
			return err
		}
	}

	for i, rule := range kind.Spec.Overrides {
		pathPrefix := fmt.Sprintf("/spec/overrides/%d", i)
		if err := validateOverrideRule(kind.Ref().String(), pathPrefix, rule); err != nil {
			return err
		}
	}

	canonSchema, err := CanonicalizeRaw(kind.Spec.Schema)
	if err != nil {
		return wrapError(CodeSchemaInvalid, kind.Ref().String(), "/spec/schema", "failed to canonicalize schema", err)
	}
	cloned := cloneKind(kind)
	cloned.Spec.Schema = canonSchema

	r.entries[key] = registeredKind{
		kind:     cloned,
		compiled: compiled,
	}
	return nil
}

func validateReferenceRule(artifact, pathPrefix string, rule ReferenceRule) error {
	if strings.TrimSpace(rule.Path) == "" {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "reference rule path cannot be empty")
	}
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, artifact, pathPrefix+"/path", "invalid JSON pointer in reference rule", err)
	}
	if len(tokens) == 0 {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "reference rule path must point inside spec")
	}
	if strings.TrimSpace(rule.TargetKind) == "" {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/target_kind", "reference rule target_kind cannot be empty")
	}
	return nil
}

func validateOverrideRule(artifact, pathPrefix string, rule OverrideRule) error {
	if strings.TrimSpace(rule.Path) == "" {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "override rule path cannot be empty")
	}
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, artifact, pathPrefix+"/path", "invalid JSON pointer in override rule", err)
	}
	if len(tokens) == 0 {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "override rule path cannot be root")
	}
	for _, tok := range tokens {
		if tok == "*" {
			return newError(CodeOverlayArrayNotAllowed, artifact, pathPrefix+"/path", "array wildcard '*' is not allowed in override rule paths")
		}
	}
	switch rule.Operation {
	case OpReplaceScalar, OpMapEntryAddOrReplace, OpMapEntryReplace:
	default:
		return newError(CodeOverlayUnsupportedOp, artifact, pathPrefix+"/operation", fmt.Sprintf("unsupported override operation %q", rule.Operation))
	}
	if rule.Min != nil && rule.Max != nil && *rule.Min > *rule.Max {
		return newError(CodeKindInvalid, artifact, pathPrefix, fmt.Sprintf("override rule min (%v) exceeds max (%v)", *rule.Min, *rule.Max))
	}
	return nil
}

// Get retrieves a registered Kind and its compiled JSON Schema by exact id and version.
func (r *KindRegistry) Get(kindID, version string) (Kind, *CompiledSchema, error) {
	entry, ok := r.entries[kindKey(kindID, version)]
	if !ok {
		return Kind{}, nil, newError(CodeKindNotFound, fmt.Sprintf("%s@%s", kindID, version), "", fmt.Sprintf("kind %s@%s is not registered", kindID, version))
	}
	return cloneKind(entry.kind), entry.compiled, nil
}

// Versions returns all registered versions for kindID in sorted deterministic order.
func (r *KindRegistry) Versions(kindID string) []string {
	var versions []string
	for _, entry := range r.entries {
		if entry.kind.Metadata.ID == kindID {
			versions = append(versions, entry.kind.Metadata.Version)
		}
	}
	sort.Strings(versions)
	return versions
}

// List returns all registered Kinds sorted deterministically by (id, version).
func (r *KindRegistry) List() []Kind {
	kinds := make([]Kind, 0, len(r.entries))
	for _, entry := range r.entries {
		kinds = append(kinds, cloneKind(entry.kind))
	}
	sort.Slice(kinds, func(i, j int) bool {
		if kinds[i].Metadata.ID != kinds[j].Metadata.ID {
			return kinds[i].Metadata.ID < kinds[j].Metadata.ID
		}
		return kinds[i].Metadata.Version < kinds[j].Metadata.Version
	})
	return kinds
}

func cloneKind(k Kind) Kind {
	cp := k
	cp.Spec.Schema = CloneBytes(k.Spec.Schema)
	if k.Spec.References != nil {
		cp.Spec.References = append([]ReferenceRule(nil), k.Spec.References...)
	}
	if k.Spec.Overrides != nil {
		cp.Spec.Overrides = make([]OverrideRule, len(k.Spec.Overrides))
		for i, o := range k.Spec.Overrides {
			cp.Spec.Overrides[i] = o
			if o.Min != nil {
				v := *o.Min
				cp.Spec.Overrides[i].Min = &v
			}
			if o.Max != nil {
				v := *o.Max
				cp.Spec.Overrides[i].Max = &v
			}
		}
	}
	return cp
}
