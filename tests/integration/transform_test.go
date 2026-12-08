package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
	"github.com/dhawalhost/orphyl/transform"
)

func TestTransformsPackEndToEndAndCLI(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/transforms")
	if err != nil {
		t.Fatalf("LoadDir transforms: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("ValidatePack transforms: %v", err)
	}

	root := engine.Reference{Kind: "transform_pipeline", ID: "order_projection", Version: "1.0.0"}
	resolver := engine.NewResolver(lp.Registry, lp.Store)

	sampleInput := json.RawMessage(`{
		"order": {"id": "ord-777"},
		"customer": {"email": "  DEV@Orphyl.IO "},
		"items": [
			{"sku": "gpu-1", "qty": 2, "unitPrice": 100},
			{"sku": "skip-me", "qty": 0, "unitPrice": 20}
		]
	}`)

	// Base (USD, 1.08 tax)
	baseGraph, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve base transforms pack: %v", err)
	}
	baseRes, err := transform.Execute(baseGraph, sampleInput)
	if err != nil {
		t.Fatalf("execute base transforms pack: %v", err)
	}
	baseLines := baseRes.Output["lineItems"].([]any)
	if len(baseLines) != 1 {
		t.Fatalf("expected 1 active line item, got %#v", baseLines)
	}
	line0 := baseLines[0].(map[string]any)
	if line0["sku"] != "GPU-1" || !engine.DeepEqualJSON(line0["lineTotal"], json.Number("216")) {
		t.Fatalf("unexpected base line item: %#v", line0)
	}

	// EU overlay (EUR, 1.2 tax) -> overlay provenance
	euGraph, err := resolver.Resolve(root, engine.Scope{"region": "eu"}, lp.Overlays)
	if err != nil {
		t.Fatalf("resolve eu transforms pack: %v", err)
	}
	euRes, err := transform.Execute(euGraph, sampleInput)
	if err != nil {
		t.Fatalf("execute eu transforms pack: %v", err)
	}
	euLines := euRes.Output["lineItems"].([]any)
	euLine0 := euLines[0].(map[string]any)
	if !engine.DeepEqualJSON(euLine0["lineTotal"], json.Number("240")) {
		t.Fatalf("expected EU lineTotal 240, got %#v", euLine0["lineTotal"])
	}
	if euRes.ParameterProvenance["/spec/taxMultiplier"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance on /spec/taxMultiplier, got %+v", euRes.ParameterProvenance)
	}

	// Exercise `orphyl transform` CLI (`--validate-only` and `--input`)
	tmpDir := t.TempDir()
	inputFile := filepath.Join(tmpDir, "input.json")
	if err := os.WriteFile(inputFile, sampleInput, 0o600); err != nil {
		t.Fatal(err)
	}

	cmdVal := exec.Command("go", "run", "./cmd/orphyl", "transform",
		"--pack", "./packs/transforms",
		"--root", "transform_pipeline/order_projection@1.0.0",
		"--validate-only",
	)
	cmdVal.Dir = filepath.Clean("../..")
	outVal, err := cmdVal.CombinedOutput()
	if err != nil {
		t.Fatalf("orphyl transform --validate-only failed: %v\n%s", err, string(outVal))
	}
	if !bytes.Contains(outVal, []byte(`"status": "valid"`)) {
		t.Fatalf("unexpected validate-only output: %s", string(outVal))
	}

	cmdRun := exec.Command("go", "run", "./cmd/orphyl", "transform",
		"--pack", "./packs/transforms",
		"--root", "transform_pipeline/order_projection@1.0.0",
		"--scope", "region=eu",
		"--overlay", "./packs/transforms/overlays/eu_mapping.json",
		"--input", inputFile,
	)
	cmdRun.Dir = filepath.Clean("../..")
	outRun, err := cmdRun.CombinedOutput()
	if err != nil {
		t.Fatalf("orphyl transform CLI failed: %v\n%s", err, string(outRun))
	}
	var cliRes transform.Result
	if err := json.Unmarshal(outRun, &cliRes); err != nil {
		t.Fatalf("decode CLI output: %v\n%s", err, string(outRun))
	}
	if meta := cliRes.Output["meta"].(map[string]any); meta["auditKey"] != "ord-777:EUR" {
		t.Fatalf("unexpected CLI auditKey: %#v", meta)
	}

	// Whole-object parameter reads (`param: "/fieldLabels"`, `{"$param": "/fieldLabels"}`, `has_param` + `param("/fieldLabels")`)
	// should propagate leaf provenance for both base and overlay-added keys.
	objPipe := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "transform_pipeline",
		Metadata:   engine.Metadata{ID: "obj_param_pipe", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "mapping_config", "id": "default_mapping", "version": "1.0.0"},
			"mode": "build",
			"steps": [
				{"id": "set_labels", "op": "set", "target": "/labels", "param": "/fieldLabels"},
				{"id": "proj_labels", "op": "project", "target": "/projected", "template": {"labels": {"$param": "/fieldLabels"}}},
				{"id": "opt_region", "op": "set", "when": "has_param('/fieldLabels/region')", "target": "/euLabels", "expr": "param('/fieldLabels')"}
			]
		}`),
	}
	if _, err := lp.Store.Put(objPipe); err != nil {
		t.Fatal(err)
	}
	objGraph, err := resolver.Resolve(objPipe.Ref(), engine.Scope{"region": "eu"}, lp.Overlays)
	if err != nil {
		t.Fatal(err)
	}
	objRes, err := transform.Execute(objGraph, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("execute object-param pipeline: %v", err)
	}
	if objRes.ParameterProvenance["/spec/fieldLabels/source"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base provenance for /spec/fieldLabels/source, got %+v", objRes.ParameterProvenance)
	}
	if objRes.ParameterProvenance["/spec/fieldLabels/region"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance for /spec/fieldLabels/region, got %+v", objRes.ParameterProvenance)
	}
	if euLabels, _ := objRes.Output["euLabels"].(map[string]any); euLabels["region"] != "eu-central" {
		t.Fatalf("expected euLabels.region = eu-central, got %#v", euLabels)
	}
}
