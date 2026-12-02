package engine

import (
	"fmt"
	"sort"
	"strings"
)

// DefinitionStore holds immutable Definition snapshots validated against a KindRegistry.
type DefinitionStore struct {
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
	if strings.TrimSpace(def.Kind) == "" {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/kind", "definition kind is required")
	}
	if def.Kind == KindType || def.Kind == OverlayType {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/kind", fmt.Sprintf("%q is a meta-kind, not a definition kind", def.Kind))
	}
	if strings.TrimSpace(def.Metadata.ID) == "" {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/metadata/id", "definition metadata.id is required")
	}
	if strings.TrimSpace(def.Metadata.Version) == "" {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/metadata/version", "definition metadata.version is required")
	}
	if def.Metadata.Version == "latest" {
		return Snapshot{}, newError(CodeDefInvalid, def.Ref().String(), "/metadata/version", "definition version \"latest\" is not allowed")
	}

	ref := def.Ref()
	key := ref.String()
	if _, exists := s.snapshots[key]; exists {
		return Snapshot{}, newError(CodeDefAlreadyExists, key, "", fmt.Sprintf("snapshot %s already exists and is immutable", key))
	}

	kindVersion, compiled, err := s.resolveKindVersion(def)
	if err != nil {
		return Snapshot{}, err
	}

	if err := compiled.Validate(key, def.Spec); err != nil {
		return Snapshot{}, err
	}

	canonSpec, err := CanonicalizeRaw(def.Spec)
	if err != nil {
		return Snapshot{}, wrapError(CodeDefInvalid, key, "/spec", "failed to canonicalize spec JSON", err)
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
		KindVersion: kindVersion,
		ContentHash: hash,
	}
	s.snapshots[key] = snap
	return cloneSnapshot(snap), nil
}

func (s *DefinitionStore) resolveKindVersion(def Definition) (string, *CompiledSchema, error) {
	artifact := def.Ref().String()
	kindVer := strings.TrimSpace(def.Metadata.KindVersion)
	if kindVer == "" {
		return "", nil, newError(
			CodeDefMissingKindVersion,
			artifact,
			"/metadata/kindVersion",
			"definition metadata.kindVersion is required to pin the exact Kind schema version",
		)
	}
	if kindVer == "latest" {
		return "", nil, newError(CodeDefInvalid, artifact, "/metadata/kindVersion", "kindVersion \"latest\" is not allowed")
	}
	_, compiled, err := s.registry.Get(def.Kind, kindVer)
	if err != nil {
		return "", nil, err
	}
	return kindVer, compiled, nil
}

// Get retrieves an immutable snapshot clone by exact Reference.
func (s *DefinitionStore) Get(ref Reference) (Snapshot, error) {
	if err := ref.Validate(ref.String(), ""); err != nil {
		return Snapshot{}, err
	}
	snap, ok := s.snapshots[ref.String()]
	if !ok {
		return Snapshot{}, newError(CodeDefNotFound, ref.String(), "", fmt.Sprintf("definition snapshot %s not found", ref.String()))
	}
	return cloneSnapshot(snap), nil
}

// HasLogicalID reports whether any version of (kind, id) exists in the store.
func (s *DefinitionStore) HasLogicalID(kind, id string) bool {
	for _, snap := range s.snapshots {
		if snap.Definition.Kind == kind && snap.Definition.Metadata.ID == id {
			return true
		}
	}
	return false
}

// List returns all snapshots matching kindID sorted deterministically by canonical key.
func (s *DefinitionStore) List(kindID string) []Snapshot {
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
