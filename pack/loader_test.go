package pack_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func TestLoadAndValidatePacks(t *testing.T) {
	for _, rel := range []string{"../packs/media", "../packs/service_policy"} {
		t.Run(rel, func(t *testing.T) {
			lp, err := pack.LoadDir(rel)
			if err != nil {
				t.Fatalf("LoadDir(%s) failed: %v", rel, err)
			}
			if err := pack.ValidatePack(lp); err != nil {
				t.Fatalf("ValidatePack(%s) failed: %v", rel, err)
			}
		})
	}
}

func TestLoadInvalidPackRejected(t *testing.T) {
	tmp := t.TempDir()
	kindsDir := filepath.Join(tmp, "kinds")
	defsDir := filepath.Join(tmp, "definitions")
	if err := os.MkdirAll(kindsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(defsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	badKind, err := os.ReadFile("../fixtures/invalid/invalid_kind_schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kindsDir, "bad.json"), badKind, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = pack.LoadDir(tmp)
	if err == nil || !engine.HasCode(err, engine.CodeSchemaInvalid) {
		t.Fatalf("expected %s, got %v", engine.CodeSchemaInvalid, err)
	}
}

func TestLoadInvalidOverlayFixtureRejectedAtApply(t *testing.T) {
	lp, err := pack.LoadDir("../packs/media")
	if err != nil {
		t.Fatal(err)
	}
	ov, err := pack.LoadOverlayFile("../fixtures/invalid/prohibited_overlay_path.json")
	if err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(lp.Registry, lp.Store)
	_, err = resolver.Resolve(
		engine.Reference{Kind: "status_mapping", ID: "delivery_status", Version: "1.0.0"},
		engine.Scope{Tenant: "acme"},
		[]engine.Overlay{ov},
	)
	if !engine.HasCode(err, engine.CodeOverlayPathNotAllowed) {
		t.Fatalf("expected %s, got %v", engine.CodeOverlayPathNotAllowed, err)
	}
}
