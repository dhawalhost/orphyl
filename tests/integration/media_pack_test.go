package integration_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

// mediaStatusMapper simulates host application code consuming resolved configuration
// with zero hardcoded status mappings.
type mediaStatusMapper struct {
	mapping map[string]string
}

func newMediaStatusMapperFromResolved(rd engine.ResolvedDefinition) (*mediaStatusMapper, error) {
	var spec struct {
		StatusType string            `json:"status_type"`
		Mapping    map[string]string `json:"mapping"`
	}
	if err := json.Unmarshal(rd.Definition.Spec, &spec); err != nil {
		return nil, err
	}
	return &mediaStatusMapper{mapping: spec.Mapping}, nil
}

func (m *mediaStatusMapper) Map(sourceStatus string) (string, bool) {
	v, ok := m.mapping[sourceStatus]
	return v, ok
}

func TestMediaPackEndToEnd(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/media")
	if err != nil {
		t.Fatalf("load media pack: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("validate media pack: %v", err)
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)

	// 1. Resolve view/delivery_overview@1.0.0 and verify dependency on datadef/delivery_metrics@1.0.0.
	viewRef := engine.Reference{Kind: "view", ID: "delivery_overview", Version: "1.0.0"}
	viewRes, err := resolver.Resolve(viewRef, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve view: %v", err)
	}
	datadefRef := engine.Reference{Kind: "datadef", ID: "delivery_metrics", Version: "1.0.0"}
	if len(viewRes.Dependencies) != 1 || viewRes.Dependencies[0] != datadefRef {
		t.Fatalf("expected dependency [%s], got %+v", datadefRef, viewRes.Dependencies)
	}
	if _, ok := viewRes.Definitions[datadefRef.String()]; !ok {
		t.Fatalf("expected %s in resolved definitions", datadefRef)
	}

	// 2. Resolve base status_mapping/delivery_status@1.0.0.
	statusRef := engine.Reference{Kind: "status_mapping", ID: "delivery_status", Version: "1.0.0"}
	baseRes, err := resolver.Resolve(statusRef, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve base status_mapping: %v", err)
	}
	baseMapper, err := newMediaStatusMapperFromResolved(baseRes.Definitions[statusRef.String()])
	if err != nil {
		t.Fatal(err)
	}

	// 3. Resolve Acme tenant with explicit overlay.
	acmeOv, err := pack.LoadOverlayFile("../../packs/media/overlays/acme_delivery_status.json")
	if err != nil {
		t.Fatalf("load acme overlay: %v", err)
	}
	acmeRes, err := resolver.Resolve(statusRef, engine.Scope{"tenant": "acme"}, []engine.Overlay{acmeOv})
	if err != nil {
		t.Fatalf("resolve acme status_mapping: %v", err)
	}
	acmeDef := acmeRes.Definitions[statusRef.String()]
	acmeMapper, err := newMediaStatusMapperFromResolved(acmeDef)
	if err != nil {
		t.Fatal(err)
	}

	// Verify behavior table from 02-media-pack-proof-example.md
	behaviorTable := []struct {
		source       string
		wantBase     string
		wantBaseOK   bool
		wantAcme     string
		wantAcmeOK   bool
	}{
		{"PENDING", "pending", true, "pending", true},
		{"IN_PROGRESS", "processing", true, "processing", true},
		{"COMPLETE", "completed", true, "completed", true},
		{"READY_FOR_EXPORT", "", false, "processing", true},
		{"DELIVERED_OK", "", false, "completed", true},
	}
	for _, row := range behaviorTable {
		gotBase, okBase := baseMapper.Map(row.source)
		if okBase != row.wantBaseOK || gotBase != row.wantBase {
			t.Errorf("base.Map(%q) = (%q, %v), want (%q, %v)", row.source, gotBase, okBase, row.wantBase, row.wantBaseOK)
		}
		gotAcme, okAcme := acmeMapper.Map(row.source)
		if okAcme != row.wantAcmeOK || gotAcme != row.wantAcme {
			t.Errorf("acme.Map(%q) = (%q, %v), want (%q, %v)", row.source, gotAcme, okAcme, row.wantAcme, row.wantAcmeOK)
		}
	}

	// Verify exact effective provenance excerpt from 02-media-pack-proof-example.md
	wantProv := map[string]engine.Provenance{
		"/spec/status_type":              {Source: "base", Definition: "status_mapping/delivery_status@1.0.0"},
		"/spec/mapping/PENDING":          {Source: "base", Definition: "status_mapping/delivery_status@1.0.0"},
		"/spec/mapping/READY_FOR_EXPORT": {Source: "overlay", Overlay: "acme-delivery-status@1.0.0", Scope: engine.Scope{"tenant": "acme"}},
		"/spec/mapping/DELIVERED_OK":     {Source: "overlay", Overlay: "acme-delivery-status@1.0.0", Scope: engine.Scope{"tenant": "acme"}},
	}
	for path, want := range wantProv {
		got, ok := acmeDef.Provenance[path]
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("provenance[%q] = %+v (exists=%v), want %+v", path, got, ok, want)
		}
	}

	// 4. Tenant isolation: non-overlaid tenant "globex" receives identical base mapping.
	globexRes, err := resolver.Resolve(statusRef, engine.Scope{"tenant": "globex"}, nil)
	if err != nil {
		t.Fatalf("resolve globex status_mapping: %v", err)
	}
	if !bytes.Equal(baseRes.Definitions[statusRef.String()].Definition.Spec, globexRes.Definitions[statusRef.String()].Definition.Spec) {
		t.Fatalf("tenant isolation violated: globex spec differs from base spec")
	}
}
