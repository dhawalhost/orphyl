package pack_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func TestLoadAndValidatePacks(t *testing.T) {
	for _, rel := range []string{"../packs/media", "../packs/service_policy", "../packs/traffic_routing"} {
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
		engine.Scope{"tenant": "acme"},
		[]engine.Overlay{ov},
	)
	if !engine.HasCode(err, engine.CodeOverlayPathNotAllowed) {
		t.Fatalf("expected %s, got %v", engine.CodeOverlayPathNotAllowed, err)
	}
}

func TestLoadUnknownEnvelopeFieldsRejected(t *testing.T) {
	t.Run("unknown field in Kind rejected", func(t *testing.T) {
		tmp := t.TempDir()
		kindsDir := filepath.Join(tmp, "kinds")
		defsDir := filepath.Join(tmp, "definitions")
		if err := os.MkdirAll(kindsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(defsDir, 0o755); err != nil {
			t.Fatal(err)
		}

		badKind := `{
		  "apiVersion": "config/v1",
		  "kind": "Kind",
		  "metadata": { "id": "cfg", "version": "1.0.0" },
		  "spec": {
		    "schema": { "type": "object" },
		    "references": [{ "path": "/ref", "targetKind": "other" }]
		  }
		}`
		if err := os.WriteFile(filepath.Join(kindsDir, "cfg.json"), []byte(badKind), 0o644); err != nil {
			t.Fatal(err)
		}

		_, err := pack.LoadDir(tmp)
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("expected unknown field error, got %v", err)
		}
	})

	t.Run("unknown field in Overlay rejected", func(t *testing.T) {
		ovPath := filepath.Join(t.TempDir(), "ov.json")
		badOv := `{
		  "apiVersion": "config/v1",
		  "kind": "Overlay",
		  "metadata": { "id": "ov1", "version": "1.0.0" },
		  "spec": {
		    "target": { "kind": "cfg", "id": "x", "version": "1.0.0" },
		    "scope": { "tenant": "acme" },
		    "changes": { "a": 1 },
		    "extra_field": true
		  }
		}`
		if err := os.WriteFile(ovPath, []byte(badOv), 0o644); err != nil {
			t.Fatal(err)
		}

		_, err := pack.LoadOverlayFile(ovPath)
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("expected unknown field error, got %v", err)
		}
	})
}
