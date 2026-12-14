package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"sync"
)

type registeredKind struct {
	kind       Kind
	compiled   *CompiledSchema
	validators []SpecValidator
}

// KindRegistry stores pack-defined Kind declarations indexed by (id, version).
type KindRegistry struct {
	mu              sync.RWMutex
	entries         map[string]registeredKind
	kindVersioning  map[string]bool
	graphValidators []GraphValidator
}

// NewKindRegistry creates an empty KindRegistry.
func NewKindRegistry() *KindRegistry {
	return &KindRegistry{
		entries:        make(map[string]registeredKind),
		kindVersioning: make(map[string]bool),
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
	if err := validateIdentifier(kind.Metadata.ID, "kind metadata.id", CodeKindInvalid, "", "/metadata/id"); err != nil {
		return err
	}
	if err := validateIdentifier(kind.Metadata.Version, "kind metadata.version", CodeKindInvalid, kind.Metadata.ID, "/metadata/version"); err != nil {
		return err
	}
	if kind.Metadata.Version == "latest" {
		return newError(CodeKindInvalid, kind.Ref().String(), "/metadata/version", "kind version \"latest\" is not allowed")
	}
	if kind.Metadata.ID == KindType || kind.Metadata.ID == OverlayType || kind.Metadata.ID == BundleType {
		return newError(CodeKindInvalid, kind.Ref().String(), "/metadata/id", fmt.Sprintf("reserved kind id %q", kind.Metadata.ID))
	}
	if err := validateMetadataMaps(CodeKindInvalid, kind.Ref().String(), kind.Metadata); err != nil {
		return err
	}
	if kind.Spec.Versioning != "" && kind.Spec.Versioning != VersioningStrict && kind.Spec.Versioning != VersioningUnversioned {
		return newError(CodeKindInvalid, kind.Ref().String(), "/spec/versioning", fmt.Sprintf("unsupported versioning mode %q; expected %q or %q", kind.Spec.Versioning, VersioningStrict, VersioningUnversioned))
	}

	key := kindKey(kind.Metadata.ID, kind.Metadata.Version)
	r.mu.RLock()
	_, exists := r.entries[key]
	existingMode, hasMode := r.kindVersioning[kind.Metadata.ID]
	r.mu.RUnlock()
	if exists {
		return newError(CodeKindAlreadyExists, kind.Ref().String(), "", fmt.Sprintf("kind %s@%s is already registered", kind.Metadata.ID, kind.Metadata.Version))
	}
	if hasMode && existingMode != kind.IsUnversioned() {
		return newError(CodeKindInvalid, kind.Ref().String(), "/spec/versioning", fmt.Sprintf("kind %q cannot mix strict and unversioned modes across versions", kind.Metadata.ID))
	}

	compiled, err := CompileSchema(kind.Metadata.ID, kind.Metadata.Version, kind.Spec.Schema)
	if err != nil {
		return err
	}

	refTokensList := make([][]string, 0, len(kind.Spec.References))
	refRulePaths := make(map[string]bool, len(kind.Spec.References))
	for i, rule := range kind.Spec.References {
		pathPrefix := fmt.Sprintf("/spec/references/%d", i)
		tokens, err := validateReferenceRule(kind.Ref().String(), pathPrefix, rule)
		if err != nil {
			return err
		}
		for j, prev := range refTokensList {
			if pathsOverlap(tokens, prev) {
				if kind.Spec.References[j].Path == rule.Path {
					return newError(CodeKindInvalid, kind.Ref().String(), pathPrefix+"/path", fmt.Sprintf("duplicate reference rule path %q", rule.Path))
				}
				return newError(CodeKindInvalid, kind.Ref().String(), pathPrefix+"/path", fmt.Sprintf("reference rule path %q overlaps with %q", rule.Path, kind.Spec.References[j].Path))
			}
		}
		refTokensList = append(refTokensList, tokens)
		refRulePaths[rule.Path] = true
	}

	overrideTokensList := make([][]string, 0, len(kind.Spec.Overrides))
	for i, rule := range kind.Spec.Overrides {
		pathPrefix := fmt.Sprintf("/spec/overrides/%d", i)
		tokens, err := validateOverrideRule(kind.Ref().String(), pathPrefix, rule)
		if err != nil {
			return err
		}
		for j, prev := range overrideTokensList {
			if pathsOverlap(tokens, prev) {
				if kind.Spec.Overrides[j].Path == rule.Path {
					return newError(CodeKindInvalid, kind.Ref().String(), pathPrefix+"/path", fmt.Sprintf("duplicate override rule path %q", rule.Path))
				}
				return newError(CodeKindInvalid, kind.Ref().String(), pathPrefix+"/path", fmt.Sprintf("override rule path %q overlaps with %q", rule.Path, kind.Spec.Overrides[j].Path))
			}
		}
		for j, refTokens := range refTokensList {
			if pathsOverlap(tokens, refTokens) {
				return newError(CodeKindInvalid, kind.Ref().String(), pathPrefix+"/path", fmt.Sprintf("override rule path %q overlaps with reference rule %q", rule.Path, kind.Spec.References[j].Path))
			}
		}
		overrideTokensList = append(overrideTokensList, tokens)
	}

	for i, rule := range kind.Spec.Constraints {
		pathPrefix := fmt.Sprintf("/spec/constraints/%d", i)
		if err := validateConstraintRule(kind.Ref().String(), pathPrefix, rule, refRulePaths); err != nil {
			return err
		}
	}

	canonSchema, err := CanonicalizeRaw(kind.Spec.Schema)
	if err != nil {
		return wrapError(CodeSchemaInvalid, kind.Ref().String(), "/spec/schema", "failed to canonicalize schema", err)
	}
	cloned := cloneKind(kind)
	cloned.Spec.Schema = canonSchema

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.entries[key]; exists {
		return newError(CodeKindAlreadyExists, kind.Ref().String(), "", fmt.Sprintf("kind %s@%s is already registered", kind.Metadata.ID, kind.Metadata.Version))
	}
	if existingMode, hasMode := r.kindVersioning[kind.Metadata.ID]; hasMode && existingMode != kind.IsUnversioned() {
		return newError(CodeKindInvalid, kind.Ref().String(), "/spec/versioning", fmt.Sprintf("kind %q cannot mix strict and unversioned modes across versions", kind.Metadata.ID))
	}
	r.entries[key] = registeredKind{
		kind:     cloned,
		compiled: compiled,
	}
	r.kindVersioning[kind.Metadata.ID] = kind.IsUnversioned()
	return nil
}

// IsUnversionedKind reports whether kindID is registered with versioning: "unversioned".
func (r *KindRegistry) IsUnversionedKind(kindID string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.kindVersioning[kindID]
}

func validateReferenceRule(artifact, pathPrefix string, rule ReferenceRule) ([]string, error) {
	if strings.TrimSpace(rule.Path) == "" {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/path", "reference rule path cannot be empty")
	}
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return nil, wrapError(CodeKindInvalid, artifact, pathPrefix+"/path", "invalid JSON pointer in reference rule", err)
	}
	if len(tokens) == 0 {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/path", "reference rule path must point inside spec")
	}
	if rule.TargetKind != "" && len(rule.TargetKinds) > 0 {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix, "reference rule cannot set both target_kind and target_kinds")
	}
	if rule.TargetKind == "" && len(rule.TargetKinds) == 0 {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/target_kind", "reference rule requires target_kind or target_kinds")
	}
	if rule.TargetKind != "" {
		if rule.TargetKind != "*" {
			if err := validateIdentifier(rule.TargetKind, "reference rule target_kind", CodeKindInvalid, artifact, pathPrefix+"/target_kind"); err != nil {
				return nil, err
			}
			if rule.TargetKind == KindType || rule.TargetKind == OverlayType || rule.TargetKind == BundleType {
				return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/target_kind", fmt.Sprintf("reference rule target_kind cannot be reserved meta-kind %q", rule.TargetKind))
			}
		}
		return tokens, nil
	}

	seen := make(map[string]bool, len(rule.TargetKinds))
	for i, tk := range rule.TargetKinds {
		elemPath := fmt.Sprintf("%s/target_kinds/%d", pathPrefix, i)
		if tk == "*" {
			if len(rule.TargetKinds) > 1 {
				return nil, newError(CodeKindInvalid, artifact, elemPath, "wildcard \"*\" in target_kinds cannot be combined with other kinds")
			}
			continue
		}
		if err := validateIdentifier(tk, "reference rule target_kinds entry", CodeKindInvalid, artifact, elemPath); err != nil {
			return nil, err
		}
		if tk == KindType || tk == OverlayType || tk == BundleType {
			return nil, newError(CodeKindInvalid, artifact, elemPath, fmt.Sprintf("reference rule target_kinds cannot include reserved meta-kind %q", tk))
		}
		if seen[tk] {
			return nil, newError(CodeKindInvalid, artifact, elemPath, fmt.Sprintf("duplicate target_kinds entry %q", tk))
		}
		seen[tk] = true
	}
	return tokens, nil
}

func validateOverrideRule(artifact, pathPrefix string, rule OverrideRule) ([]string, error) {
	if strings.TrimSpace(rule.Path) == "" {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/path", "override rule path cannot be empty")
	}
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return nil, wrapError(CodeKindInvalid, artifact, pathPrefix+"/path", "invalid JSON pointer in override rule", err)
	}
	if len(tokens) == 0 {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/path", "override rule path cannot be root")
	}
	for _, tok := range tokens {
		if tok == "*" {
			return nil, newError(CodeOverlayArrayNotAllowed, artifact, pathPrefix+"/path", "array wildcard '*' is not allowed in override rule paths")
		}
	}
	switch rule.Operation {
	case OpReplaceScalar, OpReplaceValue, OpMapEntryAddOrReplace, OpMapEntryReplace, OpArrayEntryUpsert, OpArrayEntryReplace:
	default:
		return nil, newError(CodeOverlayUnsupportedOp, artifact, pathPrefix+"/operation", fmt.Sprintf("unsupported override operation %q", rule.Operation))
	}
	if rule.Operation == OpArrayEntryUpsert || rule.Operation == OpArrayEntryReplace {
		trimmedKey := strings.TrimSpace(rule.KeyField)
		if trimmedKey == "" || trimmedKey != rule.KeyField || strings.ContainsAny(rule.KeyField, " \t\r\n") {
			return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/keyField", fmt.Sprintf("%s requires non-empty keyField without whitespace", rule.Operation))
		}
		if rule.KeyField == "$op" {
			return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/keyField", "override rule keyField cannot be reserved keyword \"$op\"")
		}
	} else if rule.KeyField != "" {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/keyField", fmt.Sprintf("keyField is only valid with %q or %q", OpArrayEntryUpsert, OpArrayEntryReplace))
	}
	if rule.Min != nil || rule.Max != nil {
		if rule.Operation != OpReplaceScalar {
			return nil, newError(CodeKindInvalid, artifact, pathPrefix, fmt.Sprintf("min/max bounds are only supported on %q override rules", OpReplaceScalar))
		}
		if rule.Min != nil && (math.IsNaN(*rule.Min) || math.IsInf(*rule.Min, 0)) {
			return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/min", "override rule min must be a finite number")
		}
		if rule.Max != nil && (math.IsNaN(*rule.Max) || math.IsInf(*rule.Max, 0)) {
			return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/max", "override rule max must be a finite number")
		}
		if rule.Min != nil && rule.Max != nil && *rule.Min > *rule.Max {
			return nil, newError(CodeKindInvalid, artifact, pathPrefix, fmt.Sprintf("override rule min (%v) exceeds max (%v)", *rule.Min, *rule.Max))
		}
	}
	if rule.AdditionalProperties && rule.Operation != OpMapEntryAddOrReplace {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/additionalProperties", fmt.Sprintf("additionalProperties is only valid with %q", OpMapEntryAddOrReplace))
	}
	if rule.AllowObjectValues && rule.Operation != OpMapEntryAddOrReplace && rule.Operation != OpMapEntryReplace {
		return nil, newError(CodeKindInvalid, artifact, pathPrefix+"/allowObjectValues", fmt.Sprintf("allowObjectValues is only valid with %q or %q", OpMapEntryAddOrReplace, OpMapEntryReplace))
	}
	return tokens, nil
}

func validateConstraintRule(artifact, pathPrefix string, rule ConstraintRule, refRulePaths map[string]bool) error {
	if strings.TrimSpace(rule.Path) == "" {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "constraint rule path cannot be empty")
	}
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, artifact, pathPrefix+"/path", "invalid JSON pointer in constraint rule", err)
	}
	if len(tokens) == 0 {
		return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "constraint rule path cannot be root")
	}
	for i, tok := range tokens {
		if tok == "@keys" && i != len(tokens)-1 {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/path", "\"@keys\" selector is only valid as the final pointer segment")
		}
	}

	switch rule.Type {
	case ConstraintSumEquals:
		if rule.RefPath != "" || rule.TargetPath != "" {
			return newError(CodeKindInvalid, artifact, pathPrefix, "sum-equals does not accept ref_path or target_path")
		}
		targetStr := string(rule.Target)
		if strings.TrimSpace(targetStr) == "" || strings.TrimSpace(targetStr) != targetStr || !json.Valid([]byte(targetStr)) {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target", fmt.Sprintf("sum-equals target %q must be a valid JSON number", targetStr))
		}
		if _, ok := new(big.Rat).SetString(targetStr); !ok {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target", fmt.Sprintf("sum-equals target %q is not a valid number", targetStr))
		}
		return nil

	case ConstraintUniqueBy:
		if rule.RefPath != "" || rule.TargetPath != "" || string(rule.Target) != "" {
			return newError(CodeKindInvalid, artifact, pathPrefix, "unique-by does not accept ref_path, target_path, or target")
		}
		return nil

	case ConstraintJSONString:
		if rule.RefPath != "" || rule.TargetPath != "" || string(rule.Target) != "" {
			return newError(CodeKindInvalid, artifact, pathPrefix, "json-string does not accept ref_path, target_path, or target")
		}
		return nil

	case ConstraintMemberOf:
		if string(rule.Target) != "" {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target", "member-of does not accept target")
		}
		if rule.RefPath != "" {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/ref_path", "member-of does not accept ref_path (use ref-member-of for cross-definition constraints)")
		}
		if strings.TrimSpace(rule.TargetPath) == "" {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "member-of requires target_path")
		}
		targetTokens, err := ParsePointer(rule.TargetPath)
		if err != nil {
			return wrapError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "invalid JSON pointer in constraint target_path", err)
		}
		if len(targetTokens) == 0 {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "constraint target_path cannot be root")
		}
		for i, tok := range targetTokens {
			if tok == "@keys" && i != len(targetTokens)-1 {
				return newError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "\"@keys\" selector is only valid as the final pointer segment")
			}
		}
		return nil

	case ConstraintRefMemberOf:
		if string(rule.Target) != "" {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target", "ref-member-of does not accept target")
		}
		if strings.TrimSpace(rule.RefPath) == "" {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/ref_path", "ref-member-of requires ref_path")
		}
		refTokens, err := ParsePointer(rule.RefPath)
		if err != nil {
			return wrapError(CodeKindInvalid, artifact, pathPrefix+"/ref_path", "invalid JSON pointer in constraint ref_path", err)
		}
		if len(refTokens) == 0 {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/ref_path", "constraint ref_path cannot be root")
		}
		for _, tok := range refTokens {
			if tok == "*" {
				return newError(CodeKindInvalid, artifact, pathPrefix+"/ref_path", "constraint ref_path cannot contain wildcard '*'")
			}
		}
		if !refRulePaths[rule.RefPath] {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/ref_path", fmt.Sprintf("constraint ref_path %q must match a declared ReferenceRule", rule.RefPath))
		}
		if strings.TrimSpace(rule.TargetPath) == "" {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "ref-member-of requires target_path")
		}
		targetTokens, err := ParsePointer(rule.TargetPath)
		if err != nil {
			return wrapError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "invalid JSON pointer in constraint target_path", err)
		}
		if len(targetTokens) == 0 {
			return newError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "constraint target_path cannot be root")
		}
		for i, tok := range targetTokens {
			if tok == "@keys" && i != len(targetTokens)-1 {
				return newError(CodeKindInvalid, artifact, pathPrefix+"/target_path", "\"@keys\" selector is only valid as the final pointer segment")
			}
		}
		return nil

	default:
		return newError(CodeKindInvalid, artifact, pathPrefix+"/type", fmt.Sprintf("unsupported constraint type %q", rule.Type))
	}
}

func pathsOverlap(a, b []string) bool {
	minLen := len(a)
	if len(b) < minLen {
		minLen = len(b)
	}
	for i := 0; i < minLen; i++ {
		if a[i] == "*" || b[i] == "*" {
			continue
		}
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Get retrieves a registered Kind and its compiled JSON Schema by exact id and version.
func (r *KindRegistry) Get(kindID, version string) (Kind, *CompiledSchema, error) {
	r.mu.RLock()
	entry, ok := r.entries[kindKey(kindID, version)]
	r.mu.RUnlock()
	if !ok {
		return Kind{}, nil, newError(CodeKindNotFound, fmt.Sprintf("%s@%s", kindID, version), "", fmt.Sprintf("kind %s@%s is not registered", kindID, version))
	}
	return cloneKind(entry.kind), entry.compiled, nil
}

// RegisterValidator attaches a custom pure Go SpecValidator hook to an already-registered
// Kind version. Validators run deterministically in registration order after JSON Schema
// and declarative ConstraintRule validation on Put, ValidateDefinition, and Resolve.
func (r *KindRegistry) RegisterValidator(kindID, version string, fn SpecValidator) error {
	artifact := kindKey(kindID, version)
	if r == nil {
		return newError(CodeKindInvalid, artifact, "", "kind registry is nil")
	}
	if fn == nil {
		return newError(CodeKindInvalid, artifact, "", "spec validator function cannot be nil")
	}
	key := kindKey(kindID, version)
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[key]
	if !ok {
		return newError(CodeKindNotFound, artifact, "", fmt.Sprintf("kind %s is not registered", artifact))
	}
	entry.validators = append(entry.validators, fn)
	r.entries[key] = entry
	return nil
}

// ValidateSpec runs any Go SpecValidator hooks registered for (kindID, version)
// against specJSON in registration order, stopping on first error.
func (r *KindRegistry) ValidateSpec(kindID, version, artifact string, specJSON []byte) error {
	errs := r.ValidateSpecAll(kindID, version, artifact, specJSON)
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// ValidateSpecAll runs all Go SpecValidator hooks registered for (kindID, version)
// against specJSON and collects every returned error.
func (r *KindRegistry) ValidateSpecAll(kindID, version, artifact string, specJSON []byte) []*Error {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	entry, ok := r.entries[kindKey(kindID, version)]
	var validators []SpecValidator
	if ok && len(entry.validators) > 0 {
		validators = append([]SpecValidator(nil), entry.validators...)
	}
	r.mu.RUnlock()

	var errs []*Error
	for _, fn := range validators {
		if err := fn(artifact, specJSON); err != nil {
			errs = append(errs, asEngineErrors(err, CodeConstraintViolation, artifact, "/spec")...)
		}
	}
	return errs
}

// RegisterGraphValidator attaches a pure, deterministic cross-definition GraphValidator hook
// to run after built-in graph constraints during BuildGraph, ValidateGraphAll, and Resolver.Resolve.
func (r *KindRegistry) RegisterGraphValidator(fn GraphValidator) error {
	if r == nil {
		return newError(CodeKindInvalid, "", "", "kind registry is nil")
	}
	if fn == nil {
		return newError(CodeKindInvalid, "", "", "graph validator function cannot be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.graphValidators = append(r.graphValidators, fn)
	return nil
}

// ValidateGraphHooks runs all registered GraphValidators against effectiveSpecs in registration order,
// stopping on the first error.
func (r *KindRegistry) ValidateGraphHooks(root Reference, effectiveSpecs map[string][]byte) error {
	errs := r.ValidateGraphHooksAll(root, effectiveSpecs)
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// ValidateGraphHooksAll runs all registered GraphValidators against cloned copies of effectiveSpecs
// and returns every returned error.
func (r *KindRegistry) ValidateGraphHooksAll(root Reference, effectiveSpecs map[string][]byte) []*Error {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	var validators []GraphValidator
	if len(r.graphValidators) > 0 {
		validators = append([]GraphValidator(nil), r.graphValidators...)
	}
	r.mu.RUnlock()
	if len(validators) == 0 {
		return nil
	}

	rootKey := root.String()
	var errs []*Error
	for _, fn := range validators {
		clonedSpecs := make(map[string][]byte, len(effectiveSpecs))
		for k, v := range effectiveSpecs {
			clonedSpecs[k] = CloneBytes(v)
		}
		if err := fn(root, clonedSpecs); err != nil {
			errs = append(errs, asEngineErrors(err, CodeConstraintViolation, rootKey, "/spec")...)
		}
	}
	return errs
}

// Versions returns all registered versions for kindID in sorted deterministic order.
func (r *KindRegistry) Versions(kindID string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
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
	r.mu.RLock()
	defer r.mu.RUnlock()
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
	cp.Metadata = cloneMetadata(k.Metadata)
	cp.Spec.Schema = CloneBytes(k.Spec.Schema)
	if k.Spec.References != nil {
		cp.Spec.References = make([]ReferenceRule, len(k.Spec.References))
		for i, r := range k.Spec.References {
			cp.Spec.References[i] = r
			if r.TargetKinds != nil {
				cp.Spec.References[i].TargetKinds = append([]string(nil), r.TargetKinds...)
			}
		}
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
	if k.Spec.Constraints != nil {
		cp.Spec.Constraints = append([]ConstraintRule(nil), k.Spec.Constraints...)
	}
	return cp
}
