package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// SnapshotReader is the minimal read-only storage interface used by BuildGraph,
// ValidateReferences, and Resolver. Host applications backed by Postgres, MongoDB,
// or caches can implement SnapshotReader directly without preloading all definitions.
type SnapshotReader interface {
	Get(ref Reference) (Snapshot, error)
	HasLogicalID(kind, id string) bool
}

func isNilSnapshotReader(r SnapshotReader) bool {
	if r == nil {
		return true
	}
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

type cachedGetResult struct {
	snap Snapshot
	err  error
}

type cachedSnapshotReader struct {
	base    SnapshotReader
	mu      sync.RWMutex
	gets    map[string]cachedGetResult
	logical map[string]bool
}

// NewCachedReader wraps base with a concurrency-safe per-instance memoizing cache for Get
// and HasLogicalID calls, avoiding duplicate DB round-trips within a single request or DAG build.
// Returns nil if base is nil.
func NewCachedReader(base SnapshotReader) SnapshotReader {
	if isNilSnapshotReader(base) {
		return nil
	}
	return &cachedSnapshotReader{
		base:    base,
		gets:    make(map[string]cachedGetResult),
		logical: make(map[string]bool),
	}
}

func (c *cachedSnapshotReader) Get(ref Reference) (Snapshot, error) {
	if err := ref.ValidateAny(ref.String(), ""); err != nil {
		return Snapshot{}, err
	}
	key := ref.String()
	c.mu.RLock()
	cached, ok := c.gets[key]
	c.mu.RUnlock()
	if ok {
		if cached.err != nil {
			return Snapshot{}, cached.err
		}
		return cloneSnapshot(cached.snap), nil
	}

	snap, err := c.base.Get(ref)

	c.mu.Lock()
	if err == nil {
		snap = cloneSnapshot(snap)
	}
	c.gets[key] = cachedGetResult{snap: snap, err: err}
	c.mu.Unlock()

	if err != nil {
		return Snapshot{}, err
	}
	return cloneSnapshot(snap), nil
}

func (c *cachedSnapshotReader) HasLogicalID(kind, id string) bool {
	key := kind + "\x00" + id
	c.mu.RLock()
	val, ok := c.logical[key]
	c.mu.RUnlock()
	if ok {
		return val
	}

	val = c.base.HasLogicalID(kind, id)
	c.mu.Lock()
	c.logical[key] = val
	c.mu.Unlock()
	return val
}

// DefinitionStore holds immutable Definition snapshots validated against a KindRegistry.
type DefinitionStore struct {
	mu        sync.RWMutex
	registry  *KindRegistry
	snapshots map[string]Snapshot
}

// NewDefinitionStore creates a new DefinitionStore bound to registry.
func NewDefinitionStore(registry *KindRegistry) *DefinitionStore {
	return &DefinitionStore{
		registry:  registry,
		snapshots: make(map[string]Snapshot),
	}
}

// ValidateDefinition validates def against registry (envelope, JSON Schema, local
// constraints, and custom Go SpecValidators), canonicalizes its spec, and builds an
// immutable Snapshot without requiring an in-memory DefinitionStore.
func ValidateDefinition(registry *KindRegistry, def Definition) (Snapshot, error) {
	if err := validateDefinitionEnvelope(registry, def); err != nil {
		return Snapshot{}, err
	}
	return validateDefinitionBody(registry, def)
}

// ValidateDefinitionAll validates def against registry (envelope, JSON Schema, all
// local constraints, and all registered SpecValidators) and collects every violation
// instead of failing fast on the first error.
func ValidateDefinitionAll(registry *KindRegistry, def Definition) (Snapshot, []*Error) {
	if err := validateDefinitionEnvelope(registry, def); err != nil {
		return Snapshot{}, asEngineErrors(err, CodeDefInvalid, def.Ref().String(), "")
	}
	key := def.Ref().String()
	kind, compiled, err := resolveKindVersion(registry, def)
	if err != nil {
		return Snapshot{}, asEngineErrors(err, CodeKindNotFound, key, "/metadata/kindVersion")
	}

	var errs []*Error
	errs = append(errs, compiled.ValidateAll(key, def.Spec)...)

	specObj, err := DecodeJSONObject(def.Spec)
	if err != nil {
		errs = append(errs, wrapError(CodeDefInvalid, key, "/spec", "definition spec must be a JSON object", err))
		return Snapshot{}, errs
	}
	canonBytes, err := CanonicalMarshal(specObj)
	if err != nil {
		errs = append(errs, wrapError(CodeDefInvalid, key, "/spec", "failed to canonicalize spec JSON", err))
		return Snapshot{}, errs
	}
	canonSpec := json.RawMessage(canonBytes)

	errs = append(errs, ValidateLocalConstraintsAll(kind, key, canonSpec)...)
	errs = append(errs, registry.ValidateSpecAll(def.Kind, kind.Metadata.Version, key, canonSpec)...)
	if len(errs) > 0 {
		return Snapshot{}, errs
	}

	storedDef := Definition{
		APIVersion: def.APIVersion,
		Kind:       def.Kind,
		Metadata:   cloneMetadata(def.Metadata),
		Spec:       canonSpec,
	}
	hash, err := CanonicalHash(storedDef)
	if err != nil {
		return Snapshot{}, []*Error{wrapError(CodeDefInvalid, key, "", "failed to compute snapshot hash", err)}
	}
	return Snapshot{
		Definition:  storedDef,
		KindVersion: kind.Metadata.Version,
		ContentHash: hash,
	}, nil
}

func validateDefinitionEnvelope(registry *KindRegistry, def Definition) error {
	if def.APIVersion != APIVersionV1 {
		return newError(CodeDefInvalid, def.Ref().String(), "/apiVersion", fmt.Sprintf("unsupported apiVersion %q; expected %q", def.APIVersion, APIVersionV1))
	}
	if err := validateIdentifier(def.Kind, "definition kind", CodeDefInvalid, def.Ref().String(), "/kind"); err != nil {
		return err
	}
	if def.Kind == KindType || def.Kind == OverlayType || def.Kind == BundleType {
		return newError(CodeDefInvalid, def.Ref().String(), "/kind", fmt.Sprintf("%q is a meta-kind, not a definition kind", def.Kind))
	}
	if err := validateIdentifier(def.Metadata.ID, "definition metadata.id", CodeDefInvalid, def.Ref().String(), "/metadata/id"); err != nil {
		return err
	}
	if err := validateMetadataMaps(CodeDefInvalid, def.Ref().String(), def.Metadata); err != nil {
		return err
	}
	if registry != nil && registry.IsUnversionedKind(def.Kind) {
		if def.Metadata.Version != "" {
			return newError(CodeDefInvalid, def.Ref().String(), "/metadata/version", fmt.Sprintf("unversioned kind %q definitions must omit metadata.version", def.Kind))
		}
		return nil
	}
	if err := validateIdentifier(def.Metadata.Version, "definition metadata.version", CodeDefInvalid, def.Ref().String(), "/metadata/version"); err != nil {
		return err
	}
	if def.Metadata.Version == "latest" {
		return newError(CodeDefInvalid, def.Ref().String(), "/metadata/version", "definition version \"latest\" is not allowed")
	}
	return nil
}

func validateDefinitionBody(registry *KindRegistry, def Definition) (Snapshot, error) {
	key := def.Ref().String()
	kind, compiled, err := resolveKindVersion(registry, def)
	if err != nil {
		return Snapshot{}, err
	}

	if err := compiled.Validate(key, def.Spec); err != nil {
		return Snapshot{}, err
	}

	specObj, err := DecodeJSONObject(def.Spec)
	if err != nil {
		return Snapshot{}, wrapError(CodeDefInvalid, key, "/spec", "definition spec must be a JSON object", err)
	}
	canonBytes, err := CanonicalMarshal(specObj)
	if err != nil {
		return Snapshot{}, wrapError(CodeDefInvalid, key, "/spec", "failed to canonicalize spec JSON", err)
	}
	canonSpec := json.RawMessage(canonBytes)

	if err := ValidateLocalConstraints(kind, key, canonSpec); err != nil {
		return Snapshot{}, err
	}
	if err := registry.ValidateSpec(def.Kind, kind.Metadata.Version, key, canonSpec); err != nil {
		return Snapshot{}, err
	}

	storedDef := Definition{
		APIVersion: def.APIVersion,
		Kind:       def.Kind,
		Metadata:   cloneMetadata(def.Metadata),
		Spec:       canonSpec,
	}

	hash, err := CanonicalHash(storedDef)
	if err != nil {
		return Snapshot{}, wrapError(CodeDefInvalid, key, "", "failed to compute snapshot hash", err)
	}

	return Snapshot{
		Definition:  storedDef,
		KindVersion: kind.Metadata.Version,
		ContentHash: hash,
	}, nil
}

// Put validates and stores a Definition snapshot.
// For strict kinds, snapshots are immutable and duplicate writes fail with CodeDefAlreadyExists.
// For unversioned kinds (Kind.Spec.Versioning == "unversioned"), valid updates atomically replace the stored snapshot in place.
func (s *DefinitionStore) Put(def Definition) (Snapshot, error) {
	if err := validateDefinitionEnvelope(s.registry, def); err != nil {
		return Snapshot{}, err
	}

	unversioned := s.registry != nil && s.registry.IsUnversionedKind(def.Kind)
	key := def.Ref().String()
	if !unversioned {
		s.mu.RLock()
		_, exists := s.snapshots[key]
		s.mu.RUnlock()
		if exists {
			return Snapshot{}, newError(CodeDefAlreadyExists, key, "", fmt.Sprintf("snapshot %s already exists and is immutable", key))
		}
	}

	snap, err := validateDefinitionBody(s.registry, def)
	if err != nil {
		return Snapshot{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !unversioned {
		if _, exists := s.snapshots[key]; exists {
			return Snapshot{}, newError(CodeDefAlreadyExists, key, "", fmt.Sprintf("snapshot %s already exists and is immutable", key))
		}
	}
	s.snapshots[key] = snap
	return cloneSnapshot(snap), nil
}

func resolveKindVersion(registry *KindRegistry, def Definition) (Kind, *CompiledSchema, error) {
	artifact := def.Ref().String()
	if strings.TrimSpace(def.Metadata.KindVersion) == "" {
		return Kind{}, nil, newError(
			CodeDefMissingKindVersion,
			artifact,
			"/metadata/kindVersion",
			"definition metadata.kindVersion is required to pin the exact Kind schema version",
		)
	}
	if err := validateIdentifier(def.Metadata.KindVersion, "definition metadata.kindVersion", CodeDefInvalid, artifact, "/metadata/kindVersion"); err != nil {
		return Kind{}, nil, err
	}
	if def.Metadata.KindVersion == "latest" {
		return Kind{}, nil, newError(CodeDefInvalid, artifact, "/metadata/kindVersion", "kindVersion \"latest\" is not allowed")
	}
	if registry == nil {
		return Kind{}, nil, newError(CodeKindNotFound, fmt.Sprintf("%s@%s", def.Kind, def.Metadata.KindVersion), "", "kind registry is nil")
	}
	kind, compiled, err := registry.Get(def.Kind, def.Metadata.KindVersion)
	if err != nil {
		return Kind{}, nil, err
	}
	return kind, compiled, nil
}

// Get retrieves a snapshot clone by Reference (strict or unversioned).
func (s *DefinitionStore) Get(ref Reference) (Snapshot, error) {
	if err := ref.ValidateAny(ref.String(), ""); err != nil {
		return Snapshot{}, err
	}
	s.mu.RLock()
	snap, ok := s.snapshots[ref.String()]
	s.mu.RUnlock()
	if !ok {
		return Snapshot{}, newError(CodeDefNotFound, ref.String(), "", fmt.Sprintf("definition snapshot %s not found", ref.String()))
	}
	return cloneSnapshot(snap), nil
}

// HasLogicalID reports whether any version of (kind, id) exists in the store.
func (s *DefinitionStore) HasLogicalID(kind, id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, snap := range s.snapshots {
		if snap.Definition.Kind == kind && snap.Definition.Metadata.ID == id {
			return true
		}
	}
	return false
}

// List returns all snapshots matching kindID sorted deterministically by canonical key.
func (s *DefinitionStore) List(kindID string) []Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Snapshot
	for _, snap := range s.snapshots {
		if kindID == "" || snap.Definition.Kind == kindID {
			out = append(out, cloneSnapshot(snap))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Definition.Ref().String() < out[j].Definition.Ref().String()
	})
	return out
}

// All returns all snapshots in deterministic canonical key order.
func (s *DefinitionStore) All() []Snapshot {
	return s.List("")
}

// FindDependents returns all direct and transitive Definitions in s that reference target.
func (s *DefinitionStore) FindDependents(target Reference) (ImpactReport, error) {
	return FindDependents(s.All(), s.registry, target)
}

func cloneSnapshot(s Snapshot) Snapshot {
	cp := s
	cp.Definition.Metadata = cloneMetadata(s.Definition.Metadata)
	cp.Definition.Spec = CloneBytes(s.Definition.Spec)
	return cp
}
