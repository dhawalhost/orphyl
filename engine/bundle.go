package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"
)

// Bundle is an immutable, self-contained, content-addressed snapshot of a validated
// definition graph rooted at Root. Freezing a Bundle captures the exact state of any
// unversioned dependencies alongside strictly versioned nodes at release time.
type Bundle struct {
	APIVersion   string              `json:"apiVersion"`
	Kind         string              `json:"kind"`
	Root         Reference           `json:"root"`
	Snapshots    map[string]Snapshot `json:"snapshots"`
	Dependencies []Reference         `json:"dependencies"`
	ContentHash  string              `json:"contentHash"`
}

type bundleHashPayload struct {
	APIVersion   string              `json:"apiVersion"`
	Kind         string              `json:"kind"`
	Root         Reference           `json:"root"`
	Snapshots    map[string]Snapshot `json:"snapshots"`
	Dependencies []Reference         `json:"dependencies"`
}

// FreezeBundle validates the full dependency graph rooted at root against store and registry
// (including typed references, cycle-freedom, and cross-definition constraints) and captures
// every reachable Snapshot into an immutable, content-addressed Bundle.
func FreezeBundle(store SnapshotReader, registry *KindRegistry, root Reference) (Bundle, error) {
	g, err := BuildGraph(store, registry, root)
	if err != nil {
		return Bundle{}, err
	}

	snapshots := make(map[string]Snapshot, len(g.Nodes))
	keys := make([]string, 0, len(g.Nodes))
	for k := range g.Nodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		snap := cloneSnapshot(g.Nodes[k])
		canonSpec, err := CanonicalizeRaw(snap.Definition.Spec)
		if err != nil {
			return Bundle{}, wrapError(CodeDefInvalid, k, "/spec", "failed to canonicalize snapshot spec for bundle", err)
		}
		snap.Definition.Spec = canonSpec
		snapHash, err := CanonicalHash(snap.Definition)
		if err != nil {
			return Bundle{}, wrapError(CodeDefInvalid, k, "", "failed to hash snapshot for bundle", err)
		}
		snap.ContentHash = snapHash
		snapshots[k] = snap
	}

	deps := make([]Reference, len(g.Dependencies))
	copy(deps, g.Dependencies)

	payload := bundleHashPayload{
		APIVersion:   APIVersionV1,
		Kind:         BundleType,
		Root:         root,
		Snapshots:    snapshots,
		Dependencies: deps,
	}
	hash, err := CanonicalHash(payload)
	if err != nil {
		return Bundle{}, wrapError(CodeDefInvalid, root.String(), "", "failed to compute bundle content hash", err)
	}

	return Bundle{
		APIVersion:   APIVersionV1,
		Kind:         BundleType,
		Root:         root,
		Snapshots:    snapshots,
		Dependencies: deps,
		ContentHash:  hash,
	}, nil
}

// VerifyBundle checks structural integrity, per-snapshot ContentHash integrity,
// and the top-level Bundle ContentHash.
func VerifyBundle(b Bundle) error {
	artifact := b.Root.String()
	if artifact == "/" || artifact == "" {
		artifact = BundleType
	}
	if b.APIVersion != APIVersionV1 {
		return newError(CodeDefInvalid, artifact, "/apiVersion", fmt.Sprintf("unsupported apiVersion %q; expected %q", b.APIVersion, APIVersionV1))
	}
	if b.Kind != BundleType {
		return newError(CodeDefInvalid, artifact, "/kind", fmt.Sprintf("expected kind %q, got %q", BundleType, b.Kind))
	}
	if err := b.Root.ValidateAny(artifact, "/root"); err != nil {
		return err
	}
	if len(b.Snapshots) == 0 {
		return newError(CodeDefInvalid, artifact, "/snapshots", "bundle snapshots cannot be empty")
	}
	rootKey := b.Root.String()
	if _, ok := b.Snapshots[rootKey]; !ok {
		return newError(CodeDefNotFound, artifact, "/snapshots", fmt.Sprintf("bundle missing root snapshot %s", rootKey))
	}

	canonSnapshots := make(map[string]Snapshot, len(b.Snapshots))
	keys := make([]string, 0, len(b.Snapshots))
	for k := range b.Snapshots {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		snap := cloneSnapshot(b.Snapshots[k])
		refKey := snap.Definition.Ref().String()
		if refKey != k {
			return newError(CodeDefInvalid, artifact, "/snapshots/"+k, fmt.Sprintf("snapshot key %q does not match definition reference %q", k, refKey))
		}
		canonSpec, err := CanonicalizeRaw(snap.Definition.Spec)
		if err != nil {
			return wrapError(CodeDefInvalid, k, "/spec", "failed to decode snapshot spec in bundle", err)
		}
		snap.Definition.Spec = canonSpec
		computedSnapHash, err := CanonicalHash(snap.Definition)
		if err != nil {
			return wrapError(CodeDefInvalid, k, "", "failed to hash snapshot in bundle", err)
		}
		if snap.ContentHash != computedSnapHash {
			return newError(CodeDefInvalid, k, "/contentHash", fmt.Sprintf("snapshot content hash mismatch: got %q, want %q", snap.ContentHash, computedSnapHash))
		}
		canonSnapshots[k] = snap
	}

	var deps []Reference
	if b.Dependencies != nil {
		deps = make([]Reference, len(b.Dependencies))
		copy(deps, b.Dependencies)
	}
	payload := bundleHashPayload{
		APIVersion:   b.APIVersion,
		Kind:         b.Kind,
		Root:         b.Root,
		Snapshots:    canonSnapshots,
		Dependencies: deps,
	}
	computedHash, err := CanonicalHash(payload)
	if err != nil {
		return wrapError(CodeDefInvalid, artifact, "/contentHash", "failed to compute bundle content hash", err)
	}
	if b.ContentHash != computedHash {
		return newError(CodeDefInvalid, artifact, "/contentHash", fmt.Sprintf("bundle content hash mismatch: got %q, want %q", b.ContentHash, computedHash))
	}
	return nil
}

// Reader returns an immutable read-only SnapshotReader backed by the snapshots frozen in b.
func (b Bundle) Reader() SnapshotReader {
	cloned := make(map[string]Snapshot, len(b.Snapshots))
	for k, snap := range b.Snapshots {
		cp := cloneSnapshot(snap)
		if len(cp.Definition.Spec) > 0 {
			cp.Definition.Spec = json.RawMessage(CloneBytes(cp.Definition.Spec))
		}
		cloned[k] = cp
	}
	return &bundleReader{snapshots: cloned}
}

type bundleReader struct {
	mu        sync.RWMutex
	snapshots map[string]Snapshot
}

func (r *bundleReader) Get(ref Reference) (Snapshot, error) {
	if err := ref.ValidateAny(ref.String(), ""); err != nil {
		return Snapshot{}, err
	}
	r.mu.RLock()
	snap, ok := r.snapshots[ref.String()]
	r.mu.RUnlock()
	if !ok {
		return Snapshot{}, newError(CodeDefNotFound, ref.String(), "", fmt.Sprintf("definition snapshot %s not found in bundle", ref.String()))
	}
	return cloneSnapshot(snap), nil
}

func (r *bundleReader) HasLogicalID(kind, id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, snap := range r.snapshots {
		if snap.Definition.Kind == kind && snap.Definition.Metadata.ID == id {
			return true
		}
	}
	return false
}
