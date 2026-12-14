package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func runCLI(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := &cliApp{
		stdin:  strings.NewReader(stdin),
		stdout: &stdout,
		stderr: &stderr,
	}
	code := app.run(args)
	return code, stdout.String(), stderr.String()
}

func decodeMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("failed to decode JSON output %q: %v", raw, err)
	}
	return out
}

func TestCLIUsageAndHelp(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "no args", args: nil, wantCode: 2},
		{name: "unknown subcommand", args: []string{"nope"}, wantCode: 2},
		{name: "help", args: []string{"help"}, wantCode: 0},
		{name: "-h", args: []string{"-h"}, wantCode: 0},
		{name: "--help", args: []string{"--help"}, wantCode: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "", tc.args...)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", code, tc.wantCode, stderr)
			}
			if stdout != "" {
				t.Fatalf("unexpected stdout: %q", stdout)
			}
			if !strings.Contains(stderr, "Usage: orphyl <command> [flags]") {
				t.Fatalf("expected usage on stderr, got %q", stderr)
			}
		})
	}
}

func TestCLIValidate(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "validate", "--pack", "../../packs/traffic_routing")
	if code != 0 {
		t.Fatalf("validate failed (code=%d): %s", code, stderr)
	}
	res := decodeMap(t, stdout)
	if res["status"] != "valid" {
		t.Fatalf("status = %v, want valid", res["status"])
	}
	if int(res["kindsCount"].(float64)) == 0 || int(res["defsCount"].(float64)) == 0 {
		t.Fatalf("expected non-zero kinds/defs counts: %v", res)
	}

	if code, _, stderr := runCLI(t, "", "validate"); code != 1 || !strings.Contains(stderr, "--pack is required") {
		t.Fatalf("expected missing --pack error, got code=%d stderr=%q", code, stderr)
	}
	if code, _, _ := runCLI(t, "", "validate", "--pack", filepath.Join(t.TempDir(), "missing")); code != 1 {
		t.Fatalf("expected error for missing pack dir, got code=%d", code)
	}
}

func TestCLIGraph(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "graph", "--pack", "../../packs/traffic_routing", "--root", "gateway_route/api_gateway@1.0.0")
	if code != 0 {
		t.Fatalf("graph failed (code=%d): %s", code, stderr)
	}
	res := decodeMap(t, stdout)
	if res["root"] != "gateway_route/api_gateway@1.0.0" {
		t.Fatalf("root = %v", res["root"])
	}
	deps, ok := res["dependencies"].([]any)
	if !ok || len(deps) == 0 {
		t.Fatalf("expected non-empty dependencies: %v", res["dependencies"])
	}
	if _, ok := res["edges"].(map[string]any); !ok {
		t.Fatalf("expected edges map: %v", res["edges"])
	}

	if code, _, stderr := runCLI(t, "", "graph", "--pack", "../../packs/traffic_routing"); code != 1 || !strings.Contains(stderr, "--pack and --root are required") {
		t.Fatalf("expected missing --root error, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, "", "graph", "--pack", "../../packs/traffic_routing", "--root", "gateway_route/does_not_exist@1.0.0")
	if code != 1 {
		t.Fatalf("expected exit code 1 for unknown root, got %d", code)
	}
	errPayload := decodeMap(t, stderr)
	if errPayload["code"] != engine.CodeDefNotFound {
		t.Fatalf("error code = %v, want %s", errPayload["code"], engine.CodeDefNotFound)
	}
}

func TestCLIResolveAndDiff(t *testing.T) {
	code, stdout, stderr := runCLI(
		t,
		"",
		"resolve",
		"--pack", "../../packs/traffic_routing",
		"--root", "gateway_route/api_gateway@1.0.0",
		"--scope", "tenant=beta",
		"--scope", "environment=prod",
		"--overlay", "../../packs/traffic_routing/overlays/beta_canary.json",
	)
	if code != 0 {
		t.Fatalf("resolve failed (code=%d): %s", code, stderr)
	}
	resolved := decodeMap(t, stdout)
	if _, ok := resolved["definitions"].(map[string]any); !ok {
		t.Fatalf("expected definitions map in resolved output: %v", resolved)
	}
	if !strings.Contains(stdout, `"source": "overlay"`) {
		t.Fatalf("expected overlay provenance in resolved output: %s", stdout)
	}

	// Test --tenant and --env shorthand flags on resolve
	code, _, stderr = runCLI(
		t,
		"",
		"resolve",
		"--pack", "../../packs/traffic_routing",
		"--root", "gateway_route/api_gateway@1.0.0",
		"--tenant", "beta",
		"--env", "prod",
		"--overlay", "../../packs/traffic_routing/overlays/beta_canary.json",
	)
	if code != 0 {
		t.Fatalf("resolve with --tenant/--env failed (code=%d): %s", code, stderr)
	}

	// Test invalid --scope
	if code, _, stderr := runCLI(t, "", "resolve", "--pack", "../../packs/traffic_routing", "--root", "gateway_route/api_gateway@1.0.0", "--scope", "badscope"); code != 1 || !strings.Contains(stderr, "invalid --scope") {
		t.Fatalf("expected invalid --scope error, got code=%d stderr=%q", code, stderr)
	}

	// Test diff
	code, stdout, stderr = runCLI(
		t,
		"",
		"diff",
		"--pack", "../../packs/traffic_routing",
		"--root", "gateway_route/api_gateway@1.0.0",
		"--tenant", "beta",
		"--env", "prod",
		"--overlay", "../../packs/traffic_routing/overlays/beta_canary.json",
	)
	if code != 0 {
		t.Fatalf("diff failed (code=%d): %s", code, stderr)
	}
	diffRes := decodeMap(t, stdout)
	if changed, _ := diffRes["changed"].(bool); !changed {
		t.Fatalf("expected diff changed=true, got %v", diffRes)
	}

	if code, _, stderr := runCLI(t, "", "diff", "--pack", "../../packs/traffic_routing"); code != 1 || !strings.Contains(stderr, "--pack and --root are required") {
		t.Fatalf("expected missing required flags error, got code=%d stderr=%q", code, stderr)
	}
}

func TestCLIMigrate(t *testing.T) {
	// Dry-run without --out-dir
	code, stdout, stderr := runCLI(
		t,
		"",
		"migrate",
		"--pack", "../../packs/service_policy",
		"--migration", "../../packs/service_policy/migrations/retry_policy_1_to_2.json",
		"--target", "retry_policy/standard_retry@1.0.0",
		"--new-version", "2.0.0",
		"--overlay", "../../packs/service_policy/overlays/enterprise_retry.json",
	)
	if code != 0 {
		t.Fatalf("migrate dry-run failed (code=%d): %s", code, stderr)
	}
	res := decodeMap(t, stdout)
	if _, ok := res["definition"].(map[string]any); !ok {
		t.Fatalf("expected definition in migrate output: %v", res)
	}

	// Write output to temp dir
	outDir := t.TempDir()
	code, stdout, stderr = runCLI(
		t,
		"",
		"migrate",
		"--pack", "../../packs/service_policy",
		"--migration", "../../packs/service_policy/migrations/retry_policy_1_to_2.json",
		"--target", "retry_policy/standard_retry@1.0.0",
		"--new-version", "2.0.0",
		"--overlay", "../../packs/service_policy/overlays/enterprise_retry.json",
		"--overlay-version", "2.0.0",
		"--out-dir", outDir,
	)
	if code != 0 {
		t.Fatalf("migrate --out-dir failed (code=%d): %s", code, stderr)
	}
	writeRes := decodeMap(t, stdout)
	written, ok := writeRes["writtenFiles"].([]any)
	if !ok || len(written) == 0 {
		t.Fatalf("expected writtenFiles in migrate output: %v", writeRes)
	}
	for _, item := range written {
		path := item.(string)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected written file %q to exist: %v", path, err)
		}
	}

	if code, _, stderr := runCLI(t, "", "migrate", "--pack", "../../packs/service_policy"); code != 1 || !strings.Contains(stderr, "required") {
		t.Fatalf("expected missing required migrate flags error, got code=%d stderr=%q", code, stderr)
	}
}

func TestCLILayer2RuntimeCommands(t *testing.T) {
	t.Run("evaluate", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, "", "evaluate", "--pack", "../../packs/decisions", "--root", "decision_table/request_triage@1.0.0", "--validate-only")
		if code != 0 {
			t.Fatalf("evaluate --validate-only failed (code=%d): %s", code, stderr)
		}
		if res := decodeMap(t, stdout); res["status"] != "valid" {
			t.Fatalf("status = %v, want valid", res["status"])
		}

		input := `{"region":"us","verified":true,"amount":500,"risk_score":10}`
		code, stdout, stderr = runCLI(t, input, "evaluate", "--pack", "../../packs/decisions", "--root", "decision_table/request_triage@1.0.0", "--input", "-")
		if code != 0 {
			t.Fatalf("evaluate --input - failed (code=%d): %s", code, stderr)
		}
		res := decodeMap(t, stdout)
		outMap, _ := res["output"].(map[string]any)
		if outMap["action"] != "approve" {
			t.Fatalf("unexpected evaluate output: %v", res)
		}

		if code, _, stderr := runCLI(t, "", "evaluate", "--pack", "../../packs/decisions", "--root", "decision_table/request_triage@1.0.0"); code != 1 || !strings.Contains(stderr, "--input or --validate-only is required") {
			t.Fatalf("expected missing input error, got code=%d stderr=%q", code, stderr)
		}
	})

	t.Run("transform", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, "", "transform", "--pack", "../../packs/transforms", "--root", "transform_pipeline/order_projection@1.0.0", "--validate-only")
		if code != 0 {
			t.Fatalf("transform --validate-only failed (code=%d): %s", code, stderr)
		}
		if res := decodeMap(t, stdout); res["status"] != "valid" {
			t.Fatalf("status = %v, want valid", res["status"])
		}

		inputFile := filepath.Join(t.TempDir(), "input.json")
		if err := os.WriteFile(inputFile, []byte(`{"order":{"id":"ord-1"},"customer":{"email":"  Alice@Example.com "},"items":[{"sku":"sku-1","qty":2,"unitPrice":10}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr = runCLI(t, "", "transform", "--pack", "../../packs/transforms", "--root", "transform_pipeline/order_projection@1.0.0", "--input", inputFile)
		if code != 0 {
			t.Fatalf("transform --input file failed (code=%d): %s", code, stderr)
		}
		res := decodeMap(t, stdout)
		outMap, _ := res["output"].(map[string]any)
		if outMap["orderId"] != "ord-1" {
			t.Fatalf("unexpected transform output: %v", res)
		}
	})

	t.Run("render", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, "", "render", "--pack", "../../packs/templates", "--root", "template_spec/order_confirmation@1.0.0", "--validate-only")
		if code != 0 {
			t.Fatalf("render --validate-only failed (code=%d): %s", code, stderr)
		}
		if res := decodeMap(t, stdout); res["status"] != "valid" {
			t.Fatalf("status = %v, want valid", res["status"])
		}

		input := `{"orderId":"ord-42","customerName":"Ada","items":[{"sku":"widget","qty":1,"unitPrice":25}]}`
		code, stdout, stderr = runCLI(t, input, "render", "--pack", "../../packs/templates", "--root", "template_spec/order_confirmation@1.0.0", "--input", "-")
		if code != 0 {
			t.Fatalf("render --input - failed (code=%d): %s", code, stderr)
		}
		res := decodeMap(t, stdout)
		parts, _ := res["parts"].(map[string]any)
		if !strings.Contains(parts["subject"].(string), "ord-42") {
			t.Fatalf("unexpected render parts: %v", parts)
		}
	})

	t.Run("run", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, "", "run", "--pack", "../../packs/workflows", "--root", "workflow_spec/order_fulfillment@1.0.0", "--validate-only")
		if code != 0 {
			t.Fatalf("run --validate-only failed (code=%d): %s", code, stderr)
		}
		if res := decodeMap(t, stdout); res["status"] != "valid" {
			t.Fatalf("status = %v, want valid", res["status"])
		}

		input := `{"orderId":"ord-99","customerEmail":"ada@example.com","amount":120,"riskScore":10,"region":"US"}`
		code, stdout, stderr = runCLI(t, input, "run", "--pack", "../../packs/workflows", "--root", "workflow_spec/order_fulfillment@1.0.0", "--dry-run", "--input", "-")
		if code != 0 {
			t.Fatalf("run --dry-run failed (code=%d): %s", code, stderr)
		}
		res := decodeMap(t, stdout)
		outMap, _ := res["output"].(map[string]any)
		if outMap["notificationStatus"] != "dry_run" {
			t.Fatalf("expected notificationStatus=dry_run, got %v", outMap)
		}
	})

	t.Run("ui", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, "", "ui", "--pack", "../../packs/ui", "--root", "ui_spec/onboarding_form@1.0.0", "--validate-only")
		if code != 0 {
			t.Fatalf("ui --validate-only failed (code=%d): %s", code, stderr)
		}
		if res := decodeMap(t, stdout); res["status"] != "valid" {
			t.Fatalf("status = %v, want valid", res["status"])
		}

		input := `{"accountType":"business","contactEmail":"ops@example.com","country":"US","companyName":"Orphyl","creditLimit":1000}`
		code, stdout, stderr = runCLI(t, input, "ui", "--pack", "../../packs/ui", "--root", "ui_spec/onboarding_form@1.0.0", "--input", "-")
		if code != 0 {
			t.Fatalf("ui --input - failed (code=%d): %s", code, stderr)
		}
		res := decodeMap(t, stdout)
		if res["title"] != "Account Onboarding Form" {
			t.Fatalf("unexpected ui title: %v", res["title"])
		}
	})
}

func TestCLIStudioValidationErrors(t *testing.T) {
	if code, _, stderr := runCLI(t, "", "studio"); code != 1 || !strings.Contains(stderr, "--pack is required") {
		t.Fatalf("expected missing --pack error, got code=%d stderr=%q", code, stderr)
	}
	if code, _, _ := runCLI(t, "", "studio", "--pack", filepath.Join(t.TempDir(), "missing")); code != 1 {
		t.Fatalf("expected error for missing pack dir, got code=%d", code)
	}
}

func TestCLIUnversionedPackAndDuplicateDetection(t *testing.T) {
	packDir := t.TempDir()
	for _, sub := range []string{"kinds", "definitions"} {
		if err := os.MkdirAll(filepath.Join(packDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	writeJSONFile := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(packDir, rel), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	writeJSONFile("kinds/field.json", `{
  "apiVersion": "config/v1",
  "kind": "Kind",
  "metadata": { "id": "field", "version": "1.0.0" },
  "spec": {
    "versioning": "unversioned",
    "schema": {
      "type": "object",
      "required": ["label"],
      "properties": { "label": { "type": "string" } }
    }
  }
}`)
	writeJSONFile("kinds/model.json", `{
  "apiVersion": "config/v1",
  "kind": "Kind",
  "metadata": { "id": "model", "version": "1.0.0" },
  "spec": {
    "schema": {
      "type": "object",
      "required": ["field"],
      "properties": { "field": { "type": "object" } }
    },
    "references": [
      { "path": "/field", "target_kind": "field", "required": true }
    ]
  }
}`)
	writeJSONFile("definitions/email_field.json", `{
  "apiVersion": "config/v1",
  "kind": "field",
  "metadata": { "id": "email", "kindVersion": "1.0.0" },
  "spec": { "label": "Email" }
}`)
	writeJSONFile("definitions/signup_model.json", `{
  "apiVersion": "config/v1",
  "kind": "model",
  "metadata": { "id": "signup", "version": "1.0.0", "kindVersion": "1.0.0" },
  "spec": { "field": { "kind": "field", "id": "email" } }
}`)

	if code, stdout, stderr := runCLI(t, "", "validate", "--pack", packDir); code != 0 {
		t.Fatalf("validate failed (code=%d): %s", code, stderr)
	} else if res := decodeMap(t, stdout); res["status"] != "valid" {
		t.Fatalf("unexpected validate status: %v", res)
	}

	if code, stdout, stderr := runCLI(t, "", "graph", "--pack", packDir, "--root", "field/email"); code != 0 {
		t.Fatalf("graph unversioned root failed (code=%d): %s", code, stderr)
	} else if res := decodeMap(t, stdout); res["root"] != "field/email" {
		t.Fatalf("unexpected graph root: %v", res["root"])
	}

	if code, stdout, stderr := runCLI(t, "", "resolve", "--pack", packDir, "--root", "model/signup@1.0.0"); code != 0 {
		t.Fatalf("resolve failed (code=%d): %s", code, stderr)
	} else if !strings.Contains(stdout, `"field/email"`) {
		t.Fatalf("expected unversioned dependency field/email in resolved output: %s", stdout)
	}

	// Duplicate unversioned definition file in the same pack must be rejected by pack.LoadDir.
	writeJSONFile("definitions/email_field_dup.json", `{
  "apiVersion": "config/v1",
  "kind": "field",
  "metadata": { "id": "email", "kindVersion": "1.0.0" },
  "spec": { "label": "Duplicate Email" }
}`)
	if _, err := pack.LoadDir(packDir); err == nil || !strings.Contains(err.Error(), "duplicate definition field/email") {
		t.Fatalf("expected duplicate unversioned definition error, got %v", err)
	}
}

func TestCLIVersionMaterializeImpactAndBundle(t *testing.T) {
	// version / --version / -v
	for _, flagName := range []string{"version", "--version", "-v"} {
		code, stdout, stderr := runCLI(t, "", flagName)
		if code != 0 || !strings.HasPrefix(stdout, "orphyl ") {
			t.Fatalf("%s failed: code=%d stdout=%q stderr=%q", flagName, code, stdout, stderr)
		}
	}

	// materialize
	code, stdout, stderr := runCLI(
		t,
		"",
		"materialize",
		"--pack", "../../packs/traffic_routing",
		"--root", "gateway_route/api_gateway@1.0.0",
		"--max-depth", "2",
		"--ref-key", "$ref",
		"--tenant", "beta",
		"--env", "prod",
		"--overlay", "../../packs/traffic_routing/overlays/beta_canary.json",
	)
	if code != 0 {
		t.Fatalf("materialize failed (code=%d): %s", code, stderr)
	}
	mat := decodeMap(t, stdout)
	if _, ok := mat["spec"].(map[string]any); !ok || !strings.Contains(stdout, `"$ref"`) {
		t.Fatalf("unexpected materialize output: %s", stdout)
	}
	if code, _, stderr := runCLI(t, "", "materialize", "--pack", "../../packs/traffic_routing"); code != 1 || !strings.Contains(stderr, "required") {
		t.Fatalf("expected missing materialize flags error, got code=%d stderr=%q", code, stderr)
	}

	// impact
	code, stdout, stderr = runCLI(t, "", "impact", "--pack", "../../packs/traffic_routing", "--target", "backend_pool/api_pool@1.0.0")
	if code != 0 {
		t.Fatalf("impact failed (code=%d): %s", code, stderr)
	}
	imp := decodeMap(t, stdout)
	direct, ok := imp["direct"].([]any)
	if !ok || len(direct) == 0 {
		t.Fatalf("expected non-empty direct dependents in impact output: %v", imp)
	}
	if code, _, stderr := runCLI(t, "", "impact", "--pack", "../../packs/traffic_routing"); code != 1 || !strings.Contains(stderr, "required") {
		t.Fatalf("expected missing impact flags error, got code=%d stderr=%q", code, stderr)
	}

	// bundle freeze (stdout)
	code, stdout, stderr = runCLI(t, "", "bundle", "freeze", "--pack", "../../packs/traffic_routing", "--root", "gateway_route/api_gateway@1.0.0")
	if code != 0 {
		t.Fatalf("bundle freeze stdout failed (code=%d): %s", code, stderr)
	}
	bnd := decodeMap(t, stdout)
	if bnd["kind"] != engine.BundleType || bnd["contentHash"] == "" {
		t.Fatalf("unexpected bundle freeze output: %v", bnd)
	}

	// bundle freeze --out + bundle verify
	bundlePath := filepath.Join(t.TempDir(), "release_bundle.json")
	code, stdout, stderr = runCLI(t, "", "bundle", "freeze", "--pack", "../../packs/traffic_routing", "--root", "gateway_route/api_gateway@1.0.0", "--out", bundlePath)
	if code != 0 {
		t.Fatalf("bundle freeze --out failed (code=%d): %s", code, stderr)
	}
	frozenSummary := decodeMap(t, stdout)
	if frozenSummary["status"] != "frozen" || frozenSummary["out"] != bundlePath {
		t.Fatalf("unexpected freeze summary: %v", frozenSummary)
	}

	code, stdout, stderr = runCLI(t, "", "bundle", "verify", "--file", bundlePath)
	if code != 0 {
		t.Fatalf("bundle verify failed (code=%d): %s", code, stderr)
	}
	verRes := decodeMap(t, stdout)
	if verRes["status"] != "valid" || int(verRes["snapshotsCount"].(float64)) == 0 {
		t.Fatalf("unexpected verify summary: %v", verRes)
	}

	// Tampered bundle fails verify
	rawBundle, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(rawBundle), frozenSummary["contentHash"].(string), "0000000000000000", 1)
	tamperedPath := filepath.Join(t.TempDir(), "tampered.json")
	if err := os.WriteFile(tamperedPath, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, "", "bundle", "verify", "--file", tamperedPath); code != 1 {
		t.Fatalf("expected bundle verify failure on tampered bundle, got code=%d", code)
	}
	if code, _, _ := runCLI(t, "", "bundle"); code != 1 {
		t.Fatalf("expected bundle error without subcommand, got code=%d", code)
	}
}

func TestBuildScopeEdgeCases(t *testing.T) {
	scope, err := buildScope([]string{" region =eu", "plan=pro"}, "acme", "prod")
	if err != nil {
		t.Fatalf("unexpected buildScope error: %v", err)
	}
	if scope["region"] != "eu" || scope["plan"] != "pro" || scope["tenant"] != "acme" || scope["environment"] != "prod" {
		t.Fatalf("unexpected scope: %v", scope)
	}

	for _, bad := range [][]string{
		{"noequals"},
		{"=val"},
		{"key="},
		{"key=   "},
		{" =val"},
	} {
		if _, err := buildScope(bad, "", ""); err == nil {
			t.Fatalf("expected error for invalid scope %v", bad)
		}
	}
}
