package studio_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
	"github.com/dhawalhost/orphyl/studio"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
	"github.com/dhawalhost/orphyl/ui"
	"github.com/dhawalhost/orphyl/workflow"
)

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			copyDir(t, srcPath, dstPath)
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStudioEmbeddedUIAndWorkspaceEndpoints(t *testing.T) {
	srv, err := studio.NewServerFromPack("../packs/traffic_routing", studio.Options{})
	if err != nil {
		t.Fatalf("NewServerFromPack: %v", err)
	}
	h := srv.Handler()

	// Embedded Vite-built React + Tailwind HTML and hashed JS/CSS assets
	indexRec := doJSON(t, h, http.MethodGet, "/", nil)
	if indexRec.Code != http.StatusOK || !strings.Contains(indexRec.Body.String(), `<div id="root"></div>`) {
		t.Fatalf("GET / failed: status=%d body=%q", indexRec.Code, indexRec.Body.String())
	}
	assetRe := regexp.MustCompile(`/assets/[^"'\s]+\.(?:js|css)`)
	assetPaths := assetRe.FindAllString(indexRec.Body.String(), -1)
	if len(assetPaths) < 2 {
		t.Fatalf("expected built JS and CSS assets in index.html, got %v", assetPaths)
	}
	for _, ap := range assetPaths {
		aRec := doJSON(t, h, http.MethodGet, ap, nil)
		if aRec.Code != http.StatusOK || aRec.Body.Len() == 0 {
			t.Fatalf("GET %s failed: status=%d len=%d", ap, aRec.Code, aRec.Body.Len())
		}
	}

	// Official Orphyl brand favicons, webmanifest, and self-hosted Montserrat font
	favSVG := doJSON(t, h, http.MethodGet, "/favicon.svg", nil)
	if favSVG.Code != http.StatusOK || !strings.Contains(favSVG.Body.String(), "<svg") {
		t.Fatalf("GET /favicon.svg failed: status=%d", favSVG.Code)
	}
	favICO := doJSON(t, h, http.MethodGet, "/favicon.ico", nil)
	if favICO.Code != http.StatusOK || favICO.Body.Len() == 0 {
		t.Fatalf("GET /favicon.ico failed: status=%d len=%d", favICO.Code, favICO.Body.Len())
	}
	manifest := doJSON(t, h, http.MethodGet, "/site.webmanifest", nil)
	if manifest.Code != http.StatusOK || !strings.Contains(manifest.Body.String(), "Orphyl Studio") {
		t.Fatalf("GET /site.webmanifest failed: status=%d body=%q", manifest.Code, manifest.Body.String())
	}
	fontRec := doJSON(t, h, http.MethodGet, "/fonts/montserrat-400.woff2", nil)
	if fontRec.Code != http.StatusOK || !bytes.HasPrefix(fontRec.Body.Bytes(), []byte("wOF2")) {
		t.Fatalf("GET /fonts/montserrat-400.woff2 failed: status=%d len=%d", fontRec.Code, fontRec.Body.Len())
	}

	// Unknown /api route returns 404 JSON instead of index HTML
	api404 := doJSON(t, h, http.MethodGet, "/api/v1/does-not-exist", nil)
	if api404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown API path, got %d", api404.Code)
	}

	// Workspace inspection
	wsRec := doJSON(t, h, http.MethodGet, "/api/v1/workspace", nil)
	if wsRec.Code != http.StatusOK {
		t.Fatalf("workspace failed: %d %s", wsRec.Code, wsRec.Body.String())
	}
	var ws studio.WorkspaceResponse
	if err := json.Unmarshal(wsRec.Body.Bytes(), &ws); err != nil {
		t.Fatal(err)
	}
	if ws.Writable || len(ws.Kinds) != 4 || len(ws.Definitions) != 4 || len(ws.Overlays) != 2 {
		t.Fatalf("unexpected workspace summary: kinds=%d defs=%d ovs=%d writable=%v", len(ws.Kinds), len(ws.Definitions), len(ws.Overlays), ws.Writable)
	}

	// Graph endpoint valid and 404 DEF_NOT_FOUND
	gRec := doJSON(t, h, http.MethodGet, "/api/v1/graph?root=gateway_route/api_gateway@1.0.0", nil)
	if gRec.Code != http.StatusOK {
		t.Fatalf("graph failed: %d %s", gRec.Code, gRec.Body.String())
	}
	var gr studio.GraphResponse
	if err := json.Unmarshal(gRec.Body.Bytes(), &gr); err != nil {
		t.Fatal(err)
	}
	if len(gr.Dependencies) != 3 {
		t.Fatalf("expected 3 dependencies, got %+v", gr.Dependencies)
	}

	g404 := doJSON(t, h, http.MethodGet, "/api/v1/graph?root=gateway_route/missing@1.0.0", nil)
	if g404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 DEF_NOT_FOUND, got %d %s", g404.Code, g404.Body.String())
	}

	// Resolve + Diff with multi-target overlays
	resRec := doJSON(t, h, http.MethodPost, "/api/v1/resolve", studio.ResolveRequest{
		Root:        "gateway_route/api_gateway@1.0.0",
		Scope:       engine.Scope{"tenant": "beta"},
		OverlayKeys: []string{"Overlay/beta-canary@1.0.0", "Overlay/beta-rate-limit@1.0.0"},
	})
	if resRec.Code != http.StatusOK {
		t.Fatalf("resolve failed: %d %s", resRec.Code, resRec.Body.String())
	}
	var rr studio.ResolveResponse
	if err := json.Unmarshal(resRec.Body.Bytes(), &rr); err != nil {
		t.Fatal(err)
	}
	if !rr.Diff.Changed || len(rr.Diff.Nodes) != 2 {
		t.Fatalf("expected 2 modified nodes in ResolveResponse.Diff, got %+v", rr.Diff)
	}

	// Duplicate overlay instance rejection
	dupRec := doJSON(t, h, http.MethodPost, "/api/v1/resolve", studio.ResolveRequest{
		Root:        "gateway_route/api_gateway@1.0.0",
		Scope:       engine.Scope{"tenant": "beta"},
		OverlayKeys: []string{"Overlay/beta-canary@1.0.0", "Overlay/beta-canary@1.0.0"},
	})
	if dupRec.Code != http.StatusBadRequest || !strings.Contains(dupRec.Body.String(), engine.CodeOverlayDuplicate) {
		t.Fatalf("expected duplicate overlay rejection, got %d %s", dupRec.Code, dupRec.Body.String())
	}

	// Same-target ordered stacking via OverlayKeys + InlineOverlays succeeds
	stackRec := doJSON(t, h, http.MethodPost, "/api/v1/resolve", studio.ResolveRequest{
		Root:        "gateway_route/api_gateway@1.0.0",
		Scope:       engine.Scope{"tenant": "beta"},
		OverlayKeys: []string{"Overlay/beta-rate-limit@1.0.0"},
		InlineOverlays: []engine.Overlay{{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: "inline-rps-override", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  engine.Reference{Kind: "rate_limit", ID: "default_limit", Version: "1.0.0"},
				Scope:   engine.Scope{"tenant": "beta"},
				Changes: json.RawMessage(`{"requests_per_sec": 3000}`),
			},
		}},
	})
	if stackRec.Code != http.StatusOK {
		t.Fatalf("expected stacked resolve to succeed, got %d %s", stackRec.Code, stackRec.Body.String())
	}
	var sr studio.ResolveResponse
	if err := json.Unmarshal(stackRec.Body.Bytes(), &sr); err != nil {
		t.Fatal(err)
	}
	rlNode := sr.Resolved.Definitions["rate_limit/default_limit@1.0.0"]
	if rlNode.Provenance["/spec/requests_per_sec"].Overlay != "inline-rps-override@1.0.0" {
		t.Fatalf("expected winning stacked overlay inline-rps-override@1.0.0, got %+v", rlNode.Provenance["/spec/requests_per_sec"])
	}
	if rlNode.Provenance["/spec/burst"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected untouched burst provenance from base, got %+v", rlNode.Provenance["/spec/burst"])
	}
}

func TestStudioAuthorDefinitionAndOverlayWorkflow(t *testing.T) {
	tmpPack := filepath.Join(t.TempDir(), "traffic_routing")
	copyDir(t, "../packs/traffic_routing", tmpPack)

	srv, err := studio.NewServerFromPack(tmpPack, studio.Options{Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Invalid Definition rejected cleanly on dry-run (sum != 100 -> CONSTRAINT_VIOLATION)
	badDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "traffic_policy",
		Metadata:   engine.Metadata{ID: "bad_tp", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"pool": {"kind": "backend_pool", "id": "api_pool", "version": "1.0.0"},
			"routes": [{"name": "primary", "backend": "v1"}],
			"weights": {"v1": 70, "v2": 20}
		}`),
	}
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: badDef,
		DryRun:     true,
	})
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), engine.CodeConstraintViolation) {
		t.Fatalf("expected CONSTRAINT_VIOLATION, got %d %s", badRec.Code, badRec.Body.String())
	}

	// Valid Definition dry-run does NOT mutate store
	goodDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "traffic_policy",
		Metadata:   engine.Metadata{ID: "studio_tp", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"pool": {"kind": "backend_pool", "id": "api_pool", "version": "1.0.0"},
			"routes": [{"name": "primary", "backend": "v1"}, {"name": "shadow", "backend": "v2"}],
			"weights": {"v1": 80, "v2": 20}
		}`),
	}
	dryRec := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: goodDef,
		DryRun:     true,
	})
	if dryRec.Code != http.StatusOK {
		t.Fatalf("expected 200 dry-run, got %d %s", dryRec.Code, dryRec.Body.String())
	}

	// Save Definition writes immutable file under definitions/
	saveRec := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: goodDef,
		DryRun:     false,
	})
	if saveRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 save, got %d %s", saveRec.Code, saveRec.Body.String())
	}
	var defResp studio.DefinitionAuthorResponse
	if err := json.Unmarshal(saveRec.Body.Bytes(), &defResp); err != nil {
		t.Fatal(err)
	}
	if !defResp.Persisted || defResp.WrittenFile == "" {
		t.Fatalf("expected writtenFile in writable mode, got %+v", defResp)
	}
	if _, err := os.Stat(defResp.WrittenFile); err != nil {
		t.Fatalf("written definition missing on disk: %v", err)
	}

	// Duplicate save rejected with 409 DEF_ALREADY_EXISTS
	dupRec := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: goodDef,
		DryRun:     false,
	})
	if dupRec.Code != http.StatusConflict || !strings.Contains(dupRec.Body.String(), engine.CodeDefAlreadyExists) {
		t.Fatalf("expected 409 DEF_ALREADY_EXISTS, got %d %s", dupRec.Code, dupRec.Body.String())
	}

	// Bounded Overlay dry-run & save (with custom non-tenant scope dimensions: region + plan)
	goodOv := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "studio-tp-ov", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "traffic_policy", ID: "studio_tp", Version: "1.0.0"},
			Scope:   engine.Scope{"region": "eu", "plan": "pro"},
			Changes: json.RawMessage(`{"weights": {"v1": 50, "v2": 50}}`),
		},
	}
	ovDry := doJSON(t, h, http.MethodPost, "/api/v1/overlays", studio.OverlayAuthorRequest{
		Overlay: goodOv,
		DryRun:  true,
	})
	if ovDry.Code != http.StatusOK {
		t.Fatalf("overlay dry-run failed: %d %s", ovDry.Code, ovDry.Body.String())
	}
	var ovResp studio.OverlayAuthorResponse
	if err := json.Unmarshal(ovDry.Body.Bytes(), &ovResp); err != nil {
		t.Fatal(err)
	}
	if len(ovResp.FieldChanges) != 2 || ovResp.Provenance["/spec/weights/v1"].Source != engine.ProvenanceSourceOverlay ||
		ovResp.Provenance["/spec/weights/v1"].Scope["region"] != "eu" || ovResp.Provenance["/spec/weights/v1"].Scope["plan"] != "pro" {
		t.Fatalf("unexpected overlay dry-run response: %+v", ovResp)
	}

	ovSave := doJSON(t, h, http.MethodPost, "/api/v1/overlays", studio.OverlayAuthorRequest{
		Overlay: goodOv,
		DryRun:  false,
	})
	if ovSave.Code != http.StatusCreated {
		t.Fatalf("overlay save failed: %d %s", ovSave.Code, ovSave.Body.String())
	}
}

func TestStudioMigrationDryRunApplyAndConcurrency(t *testing.T) {
	tmpPack := filepath.Join(t.TempDir(), "service_policy")
	copyDir(t, "../packs/service_policy", tmpPack)

	srv, err := studio.NewServerFromPack(tmpPack, studio.Options{Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Dry-run migration with 1 compatible + 1 blocked overlay
	blockedOv := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "aggressive-retry", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "retry_policy", ID: "standard_retry", Version: "1.0.0"},
			Scope:   engine.Scope{"tenant": "aggressive"},
			Changes: json.RawMessage(`{"max_attempts": 8}`),
		},
	}
	dryMig := doJSON(t, h, http.MethodPost, "/api/v1/migrations/run", studio.MigrationRunRequest{
		MigrationKey:   "Migration/retry_policy-1-to-2@1.0.0",
		Target:         "retry_policy/standard_retry@1.0.0",
		NewVersion:     "2.0.0",
		OverlayKeys:    []string{"Overlay/enterprise-retry@1.0.0"},
		InlineOverlays: []engine.Overlay{blockedOv},
		Apply:          false,
	})
	if dryMig.Code != http.StatusOK {
		t.Fatalf("migration dry-run failed: %d %s", dryMig.Code, dryMig.Body.String())
	}
	var migResp studio.MigrationRunResponse
	if err := json.Unmarshal(dryMig.Body.Bytes(), &migResp); err != nil {
		t.Fatal(err)
	}
	if migResp.Compatible || len(migResp.Overlays) != 2 || len(migResp.Dependents) != 1 {
		t.Fatalf("unexpected mixed migration result: %+v", migResp)
	}

	// Refuses Apply when blocked overlay present
	blockedApply := doJSON(t, h, http.MethodPost, "/api/v1/migrations/run", studio.MigrationRunRequest{
		MigrationKey:   "Migration/retry_policy-1-to-2@1.0.0",
		Target:         "retry_policy/standard_retry@1.0.0",
		NewVersion:     "2.0.0",
		OverlayKeys:    []string{"Overlay/enterprise-retry@1.0.0"},
		InlineOverlays: []engine.Overlay{blockedOv},
		Apply:          true,
	})
	if blockedApply.Code != http.StatusBadRequest || !strings.Contains(blockedApply.Body.String(), migrate.CodeMigrationStepFailed) {
		t.Fatalf("expected MIGRATION_STEP_FAILED on incompatible apply, got %d %s", blockedApply.Code, blockedApply.Body.String())
	}

	// Clean Apply persists 2.0.0 to store and writes files to disk without touching 1.0.0
	cleanApply := doJSON(t, h, http.MethodPost, "/api/v1/migrations/run", studio.MigrationRunRequest{
		MigrationKey: "Migration/retry_policy-1-to-2@1.0.0",
		Target:       "retry_policy/standard_retry@1.0.0",
		NewVersion:   "2.0.0",
		OverlayKeys:  []string{"Overlay/enterprise-retry@1.0.0"},
		Apply:        true,
	})
	if cleanApply.Code != http.StatusCreated {
		t.Fatalf("expected 201 clean apply, got %d %s", cleanApply.Code, cleanApply.Body.String())
	}
	var applyResp studio.MigrationRunResponse
	if err := json.Unmarshal(cleanApply.Body.Bytes(), &applyResp); err != nil {
		t.Fatal(err)
	}
	if !applyResp.Applied || len(applyResp.WrittenFiles) != 2 {
		t.Fatalf("unexpected apply response: %+v", applyResp)
	}

	// Concurrent readers under -race
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r1 := doJSON(t, h, http.MethodGet, "/api/v1/workspace", nil)
			if r1.Code != http.StatusOK {
				t.Errorf("concurrent workspace status %d", r1.Code)
			}
			r2 := doJSON(t, h, http.MethodPost, "/api/v1/resolve", studio.ResolveRequest{
				Root:        "retry_policy/standard_retry@2.0.0",
				Scope:       engine.Scope{"tenant": "enterprise"},
				OverlayKeys: []string{"Overlay/enterprise-retry@2.0.0"},
			})
			if r2.Code != http.StatusOK {
				t.Errorf("concurrent resolve v2 status %d: %s", r2.Code, r2.Body.String())
			}
		}()
	}
	wg.Wait()
}

func TestStudioDecisionEvaluateEndpoint(t *testing.T) {
	srv, err := studio.NewServerFromPack("../packs/decisions", studio.Options{})
	if err != nil {
		t.Fatalf("NewServerFromPack decisions: %v", err)
	}
	h := srv.Handler()

	// Base limits -> manual_review with base provenance
	baseRec := doJSON(t, h, http.MethodPost, "/api/v1/decisions/evaluate", studio.DecisionEvaluateRequest{
		Root:  "decision_table/request_triage@1.0.0",
		Input: json.RawMessage(`{"amount": 2500, "risk_score": 40, "region": "us", "verified": true}`),
	})
	if baseRec.Code != http.StatusOK {
		t.Fatalf("evaluate base failed: %d %s", baseRec.Code, baseRec.Body.String())
	}
	var baseRes decision.Result
	if err := json.Unmarshal(baseRec.Body.Bytes(), &baseRes); err != nil {
		t.Fatal(err)
	}
	if baseRes.Matched || !baseRes.UsedDefault || baseRes.Output["action"] != "manual_review" {
		t.Fatalf("unexpected base decision output: %+v", baseRes)
	}

	// Enterprise overlay -> approve with overlay provenance
	entRec := doJSON(t, h, http.MethodPost, "/api/v1/decisions/evaluate", studio.DecisionEvaluateRequest{
		Root:        "decision_table/request_triage@1.0.0",
		Scope:       engine.Scope{"tenant": "enterprise"},
		OverlayKeys: []string{"Overlay/enterprise-limits@1.0.0"},
		Input:       json.RawMessage(`{"amount": 2500, "risk_score": 40, "region": "us", "verified": true}`),
	})
	if entRec.Code != http.StatusOK {
		t.Fatalf("evaluate enterprise failed: %d %s", entRec.Code, entRec.Body.String())
	}
	var entRes decision.Result
	if err := json.Unmarshal(entRec.Body.Bytes(), &entRes); err != nil {
		t.Fatal(err)
	}
	if !entRes.Matched || entRes.MatchedRuleIDs[0] != "auto_approve" || entRes.Output["action"] != "approve" {
		t.Fatalf("unexpected enterprise decision output: %+v", entRes)
	}
	if entRes.ParameterProvenance["/spec/max_auto_approve_amount"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance in Studio response, got %+v", entRes.ParameterProvenance)
	}

	// Invalid input JSON rejected cleanly with 400 DECISION_INVALID
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/decisions/evaluate", studio.DecisionEvaluateRequest{
		Root:  "decision_table/request_triage@1.0.0",
		Input: json.RawMessage(`["not-an-object"]`),
	})
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), decision.CodeDecisionInvalid) {
		t.Fatalf("expected DECISION_INVALID on non-object input, got %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestTransformExecuteEndpoint(t *testing.T) {
	srv, err := studio.NewServerFromPack("../packs/transforms", studio.Options{})
	if err != nil {
		t.Fatalf("NewServerFromPack transforms: %v", err)
	}
	h := srv.Handler()

	sampleInput := json.RawMessage(`{
		"order": {"id": "ord-901"},
		"customer": {"email": "  ALICE@Example.com "},
		"items": [
			{"sku": "gpu-1", "qty": 2, "unitPrice": 100},
			{"sku": "freebie", "qty": 0, "unitPrice": 0}
		]
	}`)

	// Base mapping (USD, 1.08 tax)
	baseRec := doJSON(t, h, http.MethodPost, "/api/v1/transforms/execute", studio.TransformExecuteRequest{
		Root:  "transform_pipeline/order_projection@1.0.0",
		Input: sampleInput,
	})
	if baseRec.Code != http.StatusOK {
		t.Fatalf("transform base failed: %d %s", baseRec.Code, baseRec.Body.String())
	}
	var baseRes transform.Result
	if err := json.Unmarshal(baseRec.Body.Bytes(), &baseRes); err != nil {
		t.Fatal(err)
	}
	if baseRes.Output["orderId"] != "ord-901" {
		t.Fatalf("unexpected base orderId: %#v", baseRes.Output["orderId"])
	}
	cust, _ := baseRes.Output["customer"].(map[string]any)
	if cust["email"] != "alice@example.com" || cust["currency"] != "USD" {
		t.Fatalf("unexpected base customer output: %#v", cust)
	}
	if meta, _ := baseRes.Output["meta"].(map[string]any); meta["auditKey"] != "ord-901:USD" {
		t.Fatalf("unexpected base auditKey: %#v", meta)
	}

	// EU overlay (EUR, 1.2 tax) -> overlay provenance
	euRec := doJSON(t, h, http.MethodPost, "/api/v1/transforms/execute", studio.TransformExecuteRequest{
		Root:        "transform_pipeline/order_projection@1.0.0",
		Scope:       engine.Scope{"region": "eu"},
		OverlayKeys: []string{"Overlay/eu-mapping@1.0.0"},
		Input:       sampleInput,
	})
	if euRec.Code != http.StatusOK {
		t.Fatalf("transform eu overlay failed: %d %s", euRec.Code, euRec.Body.String())
	}
	var euRes transform.Result
	if err := json.Unmarshal(euRec.Body.Bytes(), &euRes); err != nil {
		t.Fatal(err)
	}
	euCust, _ := euRes.Output["customer"].(map[string]any)
	if euCust["currency"] != "EUR" {
		t.Fatalf("expected EUR customer currency, got %#v", euCust)
	}
	if euRes.ParameterProvenance["/spec/currency"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance on /spec/currency, got %+v", euRes.ParameterProvenance)
	}

	// Non-object input rejected with 400 TRANSFORM_INVALID
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/transforms/execute", studio.TransformExecuteRequest{
		Root:  "transform_pipeline/order_projection@1.0.0",
		Input: json.RawMessage(`["bad"]`),
	})
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), transform.CodeTransformInvalid) {
		t.Fatalf("expected TRANSFORM_INVALID on non-object input, got %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestTemplateRenderEndpoint(t *testing.T) {
	srv, err := studio.NewServerFromPack("../packs/templates", studio.Options{})
	if err != nil {
		t.Fatalf("NewServerFromPack templates: %v", err)
	}
	h := srv.Handler()

	sampleInput := json.RawMessage(`{
		"orderId": "ord-303",
		"customerName": "Alice <script>alert(1)</script>",
		"items": [
			{"sku": "gpu-1", "qty": 2, "unitPrice": 100}
		]
	}`)

	// Base render (USD, 1.08 tax, HTML XSS escaping, no promoBanner)
	baseRec := doJSON(t, h, http.MethodPost, "/api/v1/templates/render", studio.TemplateRenderRequest{
		Root:  "template_spec/order_confirmation@1.0.0",
		Input: sampleInput,
	})
	if baseRec.Code != http.StatusOK {
		t.Fatalf("template base render failed: %d %s", baseRec.Code, baseRec.Body.String())
	}
	var baseRes template.Result
	if err := json.Unmarshal(baseRec.Body.Bytes(), &baseRes); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(baseRes.Parts["subject"], "USD") {
		t.Fatalf("expected USD in base subject, got %q", baseRes.Parts["subject"])
	}
	if strings.Contains(baseRes.Parts["body"], "<script>") || !strings.Contains(baseRes.Parts["body"], "&lt;script&gt;") {
		t.Fatalf("expected HTML-escaped customerName in body, got %q", baseRes.Parts["body"])
	}
	if !strings.Contains(baseRes.Parts["body"], "Hello Alice") || strings.Contains(baseRes.Parts["body"], "promoBanner") {
		t.Fatalf("unexpected base body: %q", baseRes.Parts["body"])
	}

	// EU overlays (EUR, 1.2 tax, Guten Tag slot, promoBanner param) -> both SlotProvenance and ParameterProvenance
	euRec := doJSON(t, h, http.MethodPost, "/api/v1/templates/render", studio.TemplateRenderRequest{
		Root:        "template_spec/order_confirmation@1.0.0",
		Scope:       engine.Scope{"region": "eu"},
		OverlayKeys: []string{"Overlay/eu-template-vars@1.0.0", "Overlay/eu-slots@1.0.0"},
		Input:       sampleInput,
	})
	if euRec.Code != http.StatusOK {
		t.Fatalf("template eu overlay render failed: %d %s", euRec.Code, euRec.Body.String())
	}
	var euRes template.Result
	if err := json.Unmarshal(euRec.Body.Bytes(), &euRes); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(euRes.Parts["body"], "Guten Tag") || !strings.Contains(euRes.Parts["body"], "Free EU express shipping") || !strings.Contains(euRes.Parts["body"], "240 EUR") {
		t.Fatalf("unexpected EU rendered body: %q", euRes.Parts["body"])
	}
	if euRes.SlotProvenance["/spec/slots/greeting"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay slot provenance on /spec/slots/greeting, got %+v", euRes.SlotProvenance)
	}
	if euRes.ParameterProvenance["/spec/taxMultiplier"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay param provenance on /spec/taxMultiplier, got %+v", euRes.ParameterProvenance)
	}

	// Non-object input rejected with 400 TEMPLATE_INVALID
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/templates/render", studio.TemplateRenderRequest{
		Root:  "template_spec/order_confirmation@1.0.0",
		Input: json.RawMessage(`["bad"]`),
	})
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), template.CodeTemplateInvalid) {
		t.Fatalf("expected TEMPLATE_INVALID on non-object input, got %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestWorkflowRunEndpoint(t *testing.T) {
	srv, err := studio.NewServerFromPack(filepath.Join("..", "packs", "workflows"), studio.Options{})
	if err != nil {
		t.Fatalf("NewServerFromPack workflows: %v", err)
	}
	h := srv.Handler()

	sampleInput := json.RawMessage(`{
		"orderId": "ord-901",
		"customerEmail": "buyer@example.com",
		"amount": 500,
		"riskScore": 15,
		"region": "US"
	}`)

	// DryRun succeeds even though send_email action callback is host-registered outside Studio
	dryRec := doJSON(t, h, http.MethodPost, "/api/v1/workflows/run", studio.WorkflowRunRequest{
		Root:   "workflow_spec/order_fulfillment@1.0.0",
		Input:  sampleInput,
		DryRun: true,
	})
	if dryRec.Code != http.StatusOK {
		t.Fatalf("workflow dry-run failed: %d %s", dryRec.Code, dryRec.Body.String())
	}
	var dryRes workflow.Result
	if err := json.Unmarshal(dryRec.Body.Bytes(), &dryRes); err != nil {
		t.Fatal(err)
	}
	if !dryRes.DryRun || dryRes.Steps["notify_customer"].Status != workflow.StatusDryRun {
		t.Fatalf("expected dry_run status on notify_customer, got %+v", dryRes.Steps["notify_customer"])
	}
	if dryRes.Steps["flag_review"].Status != workflow.StatusSkipped || dryRes.Steps["flag_review"].SkipReason != workflow.SkipReasonWhenFalse || dryRes.Steps["summary"].Status != workflow.StatusCompleted {
		t.Fatalf("unexpected branch/summary state: review=%+v summary=%+v", dryRes.Steps["flag_review"], dryRes.Steps["summary"])
	}

	// Live mode fails cleanly with WORKFLOW_UNKNOWN_ACTION when notify_customer executes without a registered handler
	liveRec := doJSON(t, h, http.MethodPost, "/api/v1/workflows/run", studio.WorkflowRunRequest{
		Root:   "workflow_spec/order_fulfillment@1.0.0",
		Input:  sampleInput,
		DryRun: false,
	})
	if liveRec.Code != http.StatusBadRequest || !strings.Contains(liveRec.Body.String(), workflow.CodeWorkflowUnknownAction) {
		t.Fatalf("expected 400 WORKFLOW_UNKNOWN_ACTION in live mode, got %d %s", liveRec.Code, liveRec.Body.String())
	}

	// Live mode completes when notify_customer is skipped via upstream dependency skip
	reviewInput := json.RawMessage(`{
		"orderId": "ord-902",
		"customerEmail": "reviewer@example.com",
		"amount": 5000,
		"riskScore": 15,
		"region": "US"
	}`)
	reviewRec := doJSON(t, h, http.MethodPost, "/api/v1/workflows/run", studio.WorkflowRunRequest{
		Root:   "workflow_spec/order_fulfillment@1.0.0",
		Input:  reviewInput,
		DryRun: false,
	})
	if reviewRec.Code != http.StatusOK {
		t.Fatalf("expected manual_review workflow to succeed without notify_customer, got %d %s", reviewRec.Code, reviewRec.Body.String())
	}
	var reviewRes workflow.Result
	if err := json.Unmarshal(reviewRec.Body.Bytes(), &reviewRes); err != nil {
		t.Fatal(err)
	}
	if reviewRes.Steps["notify_customer"].Status != workflow.StatusSkipped || reviewRes.Steps["notify_customer"].SkipReason != workflow.SkipReasonDependencySkipped {
		t.Fatalf("expected notify_customer dependency_skipped, got %+v", reviewRes.Steps["notify_customer"])
	}
}

func TestUIEvaluateEndpoint(t *testing.T) {
	srv, err := studio.NewServerFromPack(filepath.Join("..", "packs", "ui"), studio.Options{})
	if err != nil {
		t.Fatalf("NewServerFromPack ui failed: %v", err)
	}
	h := srv.Handler()

	// Base US individual -> business section hidden, vatNumber absent, valid=true
	baseRec := doJSON(t, h, http.MethodPost, "/api/v1/ui/evaluate", studio.UIEvaluateRequest{
		Root:  "ui_spec/onboarding_form@1.0.0",
		Input: json.RawMessage(`{"accountType":"individual","contactEmail":"alice@example.com"}`),
	})
	if baseRec.Code != http.StatusOK {
		t.Fatalf("base ui evaluate failed: %d %s", baseRec.Code, baseRec.Body.String())
	}
	var baseRes ui.Result
	if err := json.Unmarshal(baseRec.Body.Bytes(), &baseRes); err != nil {
		t.Fatal(err)
	}
	if !baseRes.Valid || baseRes.Title != "Account Onboarding Form" {
		t.Fatalf("unexpected base ui result: %+v", baseRes)
	}

	// EU overlays with missing VAT on business -> valid=false, vatNumber present + required error, overlay provenance
	euInvalidRec := doJSON(t, h, http.MethodPost, "/api/v1/ui/evaluate", studio.UIEvaluateRequest{
		Root:        "ui_spec/onboarding_form@1.0.0",
		Scope:       engine.Scope{"region": "eu"},
		OverlayKeys: []string{"Overlay/eu-ui-config@1.0.0", "Overlay/eu-onboarding-form@1.0.0"},
		Input:       json.RawMessage(`{"accountType":"business","contactEmail":"ops@eu.de","country":"NL","companyName":"Acme BV","creditLimit":15000}`),
	})
	if euInvalidRec.Code != http.StatusOK {
		t.Fatalf("eu ui evaluate failed: %d %s", euInvalidRec.Code, euInvalidRec.Body.String())
	}
	var euRes ui.Result
	if err := json.Unmarshal(euInvalidRec.Body.Bytes(), &euRes); err != nil {
		t.Fatal(err)
	}
	if euRes.Valid || len(euRes.Errors) == 0 || euRes.Title != "EU Account Onboarding Form" {
		t.Fatalf("expected invalid EU business UI lacking VAT, got valid=%v errs=%+v title=%q", euRes.Valid, euRes.Errors, euRes.Title)
	}
	if euRes.FieldProvenance["/spec/title"].Overlay != "eu-onboarding-form@1.0.0" {
		t.Fatalf("expected overlay field provenance on /spec/title, got %+v", euRes.FieldProvenance)
	}
	if euRes.ParameterProvenance["/spec/maxCreditLimit"].Overlay != "eu-ui-config@1.0.0" {
		t.Fatalf("expected overlay parameter provenance on /spec/maxCreditLimit, got %+v", euRes.ParameterProvenance)
	}

	// Non-object input rejected with 400 UI_INVALID
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/ui/evaluate", studio.UIEvaluateRequest{
		Root:  "ui_spec/onboarding_form@1.0.0",
		Input: json.RawMessage(`["bad"]`),
	})
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), ui.CodeUIInvalid) {
		t.Fatalf("expected UI_INVALID on non-object input, got %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestStudioMaterializeImpactBundleAndUnversionedAuthoring(t *testing.T) {
	reg := engine.NewKindRegistry()
	for _, k := range []engine.Kind{
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "field", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Versioning: engine.VersioningUnversioned,
				Schema:     json.RawMessage(`{"type":"object","required":["label"],"properties":{"label":{"type":"string"}}}`),
			},
		},
		{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.KindType,
			Metadata:   engine.Metadata{ID: "model", Version: "1.0.0"},
			Spec: engine.KindSpec{
				Schema:     json.RawMessage(`{"type":"object","required":["field"],"properties":{"field":{"type":"object"}}}`),
				References: []engine.ReferenceRule{{Path: "/field", TargetKind: "field", Required: true}},
			},
		},
	} {
		if err := reg.Register(k); err != nil {
			t.Fatal(err)
		}
	}
	store := engine.NewDefinitionStore(reg)
	packDir := t.TempDir()
	srv, err := studio.NewServer(reg, store, nil, nil, studio.Options{PackDir: packDir, Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Author unversioned leaf, then update it in place (--write enabled)
	leaf1 := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "field",
			Metadata:   engine.Metadata{ID: "email", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"label":"Email v1"}`),
		},
	})
	if leaf1.Code != http.StatusCreated {
		t.Fatalf("author unversioned v1 failed: %d %s", leaf1.Code, leaf1.Body.String())
	}
	leaf2 := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "field",
			Metadata:   engine.Metadata{ID: "email", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"label":"Email v2"}`),
		},
	})
	if leaf2.Code != http.StatusCreated {
		t.Fatalf("in-place unversioned update failed: %d %s", leaf2.Code, leaf2.Body.String())
	}

	// Author strict root referencing unversioned leaf
	rootRec := doJSON(t, h, http.MethodPost, "/api/v1/definitions", studio.DefinitionAuthorRequest{
		Definition: engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "model",
			Metadata:   engine.Metadata{ID: "signup", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"field":{"kind":"field","id":"email"}}`),
		},
	})
	if rootRec.Code != http.StatusCreated {
		t.Fatalf("author root failed: %d %s", rootRec.Code, rootRec.Body.String())
	}

	// Materialize
	matRec := doJSON(t, h, http.MethodPost, "/api/v1/materialize", studio.MaterializeRequest{
		Root:             "model/signup@1.0.0",
		RefAnnotationKey: "$ref",
	})
	if matRec.Code != http.StatusOK {
		t.Fatalf("materialize endpoint failed: %d %s", matRec.Code, matRec.Body.String())
	}
	var mat engine.MaterializedGraph
	if err := json.Unmarshal(matRec.Body.Bytes(), &mat); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mat.Spec), "Email v2") || mat.Provenance["/spec/field/label"].Definition != "field/email" {
		t.Fatalf("unexpected materialized response: spec=%s prov=%+v", mat.Spec, mat.Provenance)
	}

	// Impact
	impRec := doJSON(t, h, http.MethodGet, "/api/v1/impact?target=field/email", nil)
	if impRec.Code != http.StatusOK {
		t.Fatalf("impact endpoint failed: %d %s", impRec.Code, impRec.Body.String())
	}
	var imp engine.ImpactReport
	if err := json.Unmarshal(impRec.Body.Bytes(), &imp); err != nil {
		t.Fatal(err)
	}
	if len(imp.Direct) != 1 || imp.Direct[0].Dependent.String() != "model/signup@1.0.0" {
		t.Fatalf("unexpected impact report: %+v", imp)
	}

	// Bundle freeze
	bndRec := doJSON(t, h, http.MethodPost, "/api/v1/bundle", studio.BundleFreezeRequest{Root: "model/signup@1.0.0"})
	if bndRec.Code != http.StatusOK {
		t.Fatalf("bundle endpoint failed: %d %s", bndRec.Code, bndRec.Body.String())
	}
	var bnd engine.Bundle
	if err := json.Unmarshal(bndRec.Body.Bytes(), &bnd); err != nil {
		t.Fatal(err)
	}
	if err := engine.VerifyBundle(bnd); err != nil {
		t.Fatalf("studio frozen bundle failed VerifyBundle: %v", err)
	}
}
