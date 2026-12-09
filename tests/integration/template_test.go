package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
	"github.com/dhawalhost/orphyl/template"
)

func TestTemplatesPackEndToEndAndCLI(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/templates")
	if err != nil {
		t.Fatalf("LoadDir templates: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("ValidatePack templates: %v", err)
	}

	root := engine.Reference{Kind: "template_spec", ID: "order_confirmation", Version: "1.0.0"}
	resolver := engine.NewResolver(lp.Registry, lp.Store)

	sampleInput := json.RawMessage(`{
		"orderId": "ord-888",
		"customerName": "Alice <Admin>",
		"items": [
			{"sku": "gpu-1", "qty": 2, "unitPrice": 100}
		]
	}`)

	// Base (USD, 1.08 tax -> 216 USD, Hello greeting, HTML-escaped name)
	baseGraph, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve base templates pack: %v", err)
	}
	baseRes, err := template.Render(baseGraph, sampleInput)
	if err != nil {
		t.Fatalf("render base templates pack: %v", err)
	}
	if baseRes.Parts["subject"] != "[Orphyl Store] Order ord-888 (USD)" {
		t.Fatalf("unexpected base subject: %q", baseRes.Parts["subject"])
	}
	if !strings.Contains(baseRes.Parts["body"], "Hello Alice &lt;Admin&gt;") || !strings.Contains(baseRes.Parts["body"], "GPU-1: 216 USD") {
		t.Fatalf("unexpected base body: %q", baseRes.Parts["body"])
	}
	if strings.Contains(baseRes.Parts["body"], "Free EU express shipping") {
		t.Fatalf("did not expect EU promo banner in base render: %q", baseRes.Parts["body"])
	}

	// EU multi-target overlays (eu_template_vars + eu_slots)
	euGraph, err := resolver.Resolve(root, engine.Scope{"region": "eu"}, lp.Overlays)
	if err != nil {
		t.Fatalf("resolve eu templates pack: %v", err)
	}
	euRes, err := template.Render(euGraph, sampleInput)
	if err != nil {
		t.Fatalf("render eu templates pack: %v", err)
	}
	if !strings.Contains(euRes.Parts["body"], "Guten Tag Alice &lt;Admin&gt;") ||
		!strings.Contains(euRes.Parts["body"], "Free EU express shipping") ||
		!strings.Contains(euRes.Parts["body"], "GPU-1: 240 EUR") {
		t.Fatalf("unexpected EU rendered body: %q", euRes.Parts["body"])
	}
	if euRes.SlotProvenance["/spec/slots/greeting"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay slot provenance on /spec/slots/greeting, got %+v", euRes.SlotProvenance)
	}
	if euRes.ParameterProvenance["/spec/taxMultiplier"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay param provenance on /spec/taxMultiplier, got %+v", euRes.ParameterProvenance)
	}

	// Exercise `orphyl render` CLI (`--validate-only` and `--input`)
	tmpDir := t.TempDir()
	inputFile := filepath.Join(tmpDir, "input.json")
	if err := os.WriteFile(inputFile, sampleInput, 0o600); err != nil {
		t.Fatal(err)
	}

	cmdVal := exec.Command("go", "run", "./cmd/orphyl", "render",
		"--pack", "./packs/templates",
		"--root", "template_spec/order_confirmation@1.0.0",
		"--validate-only",
	)
	cmdVal.Dir = filepath.Clean("../..")
	outVal, err := cmdVal.CombinedOutput()
	if err != nil {
		t.Fatalf("orphyl render --validate-only failed: %v\n%s", err, string(outVal))
	}
	if !bytes.Contains(outVal, []byte(`"status": "valid"`)) {
		t.Fatalf("unexpected validate-only output: %s", string(outVal))
	}

	cmdRun := exec.Command("go", "run", "./cmd/orphyl", "render",
		"--pack", "./packs/templates",
		"--root", "template_spec/order_confirmation@1.0.0",
		"--scope", "region=eu",
		"--overlay", "./packs/templates/overlays/eu_template_vars.json",
		"--overlay", "./packs/templates/overlays/eu_slots.json",
		"--input", inputFile,
	)
	cmdRun.Dir = filepath.Clean("../..")
	outRun, err := cmdRun.CombinedOutput()
	if err != nil {
		t.Fatalf("orphyl render CLI failed: %v\n%s", err, string(outRun))
	}
	var cliRes template.Result
	if err := json.Unmarshal(outRun, &cliRes); err != nil {
		t.Fatalf("decode CLI output: %v\n%s", err, string(outRun))
	}
	if !strings.Contains(cliRes.Parts["subject"], "(EUR)") {
		t.Fatalf("unexpected CLI subject: %q", cliRes.Parts["subject"])
	}
}
