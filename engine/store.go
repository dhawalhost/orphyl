package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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

// Put validates and stores an immutable Definition snapshot.
func (s *DefinitionStore) Put(def Definition) (Snapshot, error) {
	if def.APIVersion != APIVersionV1 {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/apiVersion", fmt.Sprintf("unsupported apiVersion %q; expected %q", def.APIVersion, APIVersionV1))
	}
	if err := validateIdentifier(def.Kind, "definition kind", CodeDefInvalid, def.Ref().String(), "/kind"); err != nil {
		return Snapshot{}, err
	}
	if def.Kind == KindType || def.Kind == OverlayType {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/kind", fmt.Sprintf("%q is a meta-kind, not a definition kind", def.Kind))
	}
	if err := validateIdentifier(def.Metadata.ID, "definition metadata.id", CodeDefInvalid, def.Ref().String(), "/metadata/id"); err != nil {
		return Snapshot{}, err
	}
	if err := validateIdentifier(def.Metadata.Version, "definition metadata.version", CodeDefInvalid, def.Ref().String(), "/metadata/version"); err != nil {
		return Snapshot{}, err
	}
	if def.Metadata.Version == "latest" {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/metadata/version", "definition version \"latest\" is not allowed")
	}

	ref := def.Ref()
	key := ref.String()
	s.mu.RLock()
	_, exists := s.snapshots[key]
	s.mu.RUnlock()
	if exists {
		return Snapshot{}, newError(CodeDefAlreadyExists, key, "", fmt.Sprintf("snapshot %s already exists and is immutable", key))
	}

	kind, compiled, err := s.resolveKindVersion(def)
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

	storedDef := Definition{
		APIVersion: def.APIVersion,
		Kind:       def.Kind,
		Metadata:   def.Metadata,
		Spec:       canonSpec,
	}

	hash, err := CanonicalHash(storedDef)
	if err != nil {
		return Snapshot{}, wrapError(CodeDefInvalid, key, "", "failed to compute snapshot hash", err)
	}

	snap := Snapshot{
		Definition:  storedDef,
		KindVersion: kind.Metadata.Version,
		ContentHash: hash,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.snapshots[key]; exists {
		return Snapshot{}, newError(CodeDefAlreadyExists, key, "", fmt.Sprintf("snapshot %s already exists and is immutable", key))
	}
	s.snapshots[key] = snap
	return cloneSnapshot(snap), nil
}

func (s *DefinitionStore) resolveKindVersion(def Definition) (Kind, *CompiledSchema, error) {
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
	if s.registry == nil {
		return Kind{}, nil, newError(CodeKindNotFound, fmt.Sprintf("%s@%s", def.Kind, def.Metadata.KindVersion), "", "kind registry is nil")
	}
	kind, compiled, err := s.registry.Get(def.Kind, def.Metadata.KindVersion)
	if err != nil {
		return Kind{}, nil, err
	}
	return kind, compiled, nil
}

// Get retrieves an immutable snapshot clone by exact Reference.
func (s *DefinitionStore) Get(ref Reference) (Snapshot, error) {
	if err := ref.Validate(ref.String(), ""); err != nil {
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

func cloneSnapshot(s Snapshot) Snapshot {
	cp := s
	cp.Definition.Spec = CloneBytes(s.Definition.Spec)
	return cp
}
