package integration_test

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
	"github.com/dhawalhost/orphyl/ui"
)

func TestUIPackOnboardingEndToEndAndCLI(t *testing.T) {
	packDir := filepath.Join("..", "..", "packs", "ui")
	lp, err := pack.LoadDir(packDir)
	if err != nil {
		t.Fatalf("LoadDir ui failed: %v", err)
	}

	root := engine.Reference{Kind: ui.DefaultKindID, ID: "onboarding_form", Version: "1.0.0"}
	resolver := engine.NewResolver(lp.Registry, lp.Store)

	// 1. Base US individual -> business section hidden, vatNumber not present, valid=true
	usGraph, err := resolver.Resolve(root, nil, nil)
	if err != nil {
		t.Fatalf("resolve base ui graph: %v", err)
	}
	usRes, err := ui.Evaluate(usGraph, json.RawMessage(`{"accountType":"individual","contactEmail":"alice@example.com"}`))
	if err != nil {
		t.Fatalf("US evaluate failed: %v", err)
	}
	if !usRes.Valid || usRes.Values["displaySummary"] != "INDIVIDUAL · US" {
		t.Fatalf("unexpected US ui result: valid=%v values=%+v errs=%+v", usRes.Valid, usRes.Values, usRes.Errors)
	}
	if usRes.FieldProvenance["/spec/title"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base field provenance on /spec/title, got %+v", usRes.FieldProvenance)
	}

	// 2. EU overlays: vatNumber upserted + required, NL country option added, maxCreditLimit raised to 50000
	euGraph, err := resolver.Resolve(root, engine.Scope{"region": "eu"}, lp.Overlays)
	if err != nil {
		t.Fatalf("resolve EU ui graph: %v", err)
	}

	euBadRes, err := ui.Evaluate(euGraph, json.RawMessage(`{
		"accountType": "business",
		"contactEmail": "ops@eu.de",
		"country": "NL",
		"companyName": "Acme BV",
		"creditLimit": 15000,
		"vatNumber": "BAD"
	}`))
	if err != nil {
		t.Fatalf("EU invalid evaluate failed: %v", err)
	}
	if euBadRes.Valid || len(euBadRes.Errors) != 1 || euBadRes.Errors[0].FieldID != "vatNumber" {
		t.Fatalf("expected vatNumber pattern error, got valid=%v errors=%+v", euBadRes.Valid, euBadRes.Errors)
	}
	if len(euBadRes.Warnings) != 1 {
		t.Fatalf("expected high-limit justification warning, got %+v", euBadRes.Warnings)
	}

	euGoodRes, err := ui.Evaluate(euGraph, json.RawMessage(`{
		"accountType": "business",
		"contactEmail": "ops@eu.de",
		"country": "NL",
		"companyName": "Acme BV",
		"creditLimit": 15000,
		"vatNumber": "NL12345678B01",
		"riskOverrideNote": "Enterprise approved"
	}`))
	if err != nil {
		t.Fatalf("EU valid evaluate failed: %v", err)
	}
	if !euGoodRes.Valid || euGoodRes.Title != "EU Account Onboarding Form" || len(euGoodRes.Warnings) != 0 {
		t.Fatalf("expected valid EU ui result with 0 warnings, got valid=%v errs=%+v warns=%+v", euGoodRes.Valid, euGoodRes.Errors, euGoodRes.Warnings)
	}
	if euGoodRes.FieldProvenance["/spec/title"].Overlay != "eu-onboarding-form@1.0.0" {
		t.Fatalf("expected eu-onboarding-form provenance on /spec/title, got %+v", euGoodRes.FieldProvenance)
	}
	if euGoodRes.ParameterProvenance["/spec/maxCreditLimit"].Overlay != "eu-ui-config@1.0.0" {
		t.Fatalf("expected eu-ui-config provenance on /spec/maxCreditLimit, got %+v", euGoodRes.ParameterProvenance)
	}

	// 3. CLI `orphyl ui --validate-only` and `orphyl ui --input -`
	binPath := filepath.Join(t.TempDir(), "orphyl")
	buildCmd := exec.Command("go", "build", "-o", binPath, "../../cmd/orphyl")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/orphyl failed: %v\n%s", err, out)
	}

	valCmd := exec.Command(binPath, "ui", "--pack", packDir, "--root", root.String(), "--validate-only")
	if out, err := valCmd.CombinedOutput(); err != nil {
		t.Fatalf("orphyl ui --validate-only failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), `"status": "valid"`) {
		t.Fatalf("unexpected validate-only output: %s", out)
	}

	evalCmd := exec.Command(binPath, "ui", "--pack", packDir, "--root", root.String(), "--scope", "region=eu", "--overlay", filepath.Join(packDir, "overlays", "eu_ui_config.json"), "--overlay", filepath.Join(packDir, "overlays", "eu_onboarding_form.json"), "--input", "-")
	evalCmd.Stdin = bytes.NewBufferString(`{"accountType":"business","contactEmail":"ops@eu.de","country":"NL","companyName":"Acme BV","creditLimit":15000,"vatNumber":"NL12345678B01","riskOverrideNote":"ok"}`)
	out, err := evalCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("orphyl ui failed: %v\n%s", err, out)
	}
	var cliRes ui.Result
	if err := json.Unmarshal(out, &cliRes); err != nil {
		t.Fatalf("unmarshal CLI ui result: %v\n%s", err, out)
	}
	if !cliRes.Valid || cliRes.Title != "EU Account Onboarding Form" {
		t.Fatalf("unexpected CLI ui result: %+v", cliRes)
	}
}
