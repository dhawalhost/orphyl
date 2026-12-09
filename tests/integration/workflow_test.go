package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
	"github.com/dhawalhost/orphyl/workflow"
)

func TestWorkflowPackOrderFulfillmentEndToEnd(t *testing.T) {
	packDir := filepath.Join("..", "..", "packs", "workflows")
	lp, err := pack.LoadDir(packDir)
	if err != nil {
		t.Fatalf("LoadDir workflows failed: %v", err)
	}

	root := engine.Reference{
		Kind:    workflow.DefaultKindID,
		ID:      "order_fulfillment",
		Version: "1.0.0",
	}
	resolver := engine.NewResolver(lp.Registry, lp.Store)

	// 1. Default US auto-approve with live ActionFunc
	usGraph, err := resolver.Resolve(root, nil, nil)
	if err != nil {
		t.Fatalf("resolve US workflow graph: %v", err)
	}

	eng := workflow.NewEngine()
	var sentPayloads []map[string]any
	if err := eng.RegisterAction("send_email", func(_ context.Context, in map[string]any, _ any) (any, error) {
		sentPayloads = append(sentPayloads, in)
		return map[string]any{"messageId": "msg-us-1", "channel": in["channel"]}, nil
	}); err != nil {
		t.Fatal(err)
	}

	usRes, err := eng.Run(context.Background(), usGraph, json.RawMessage(`{
		"orderId": "ord-100",
		"customerEmail": "alice@example.com",
		"amount": 500,
		"riskScore": 20,
		"region": "US"
	}`))
	if err != nil {
		t.Fatalf("US auto-approve workflow failed: %v", err)
	}
	if usRes.Output["route"] != "auto_approve" || usRes.Output["notificationStatus"] != workflow.StatusCompleted {
		t.Fatalf("unexpected US workflow output: %+v", usRes.Output)
	}
	if len(sentPayloads) != 1 || !strings.Contains(sentPayloads[0]["body"].(string), "540 USD") {
		t.Fatalf("expected 540 USD in live email body, got %+v", sentPayloads)
	}
	if usRes.ParameterProvenance["/spec/notifyChannel"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base provenance on /spec/notifyChannel, got %+v", usRes.ParameterProvenance)
	}
	if usRes.Steps["triage"].ParameterProvenance["/spec/max_auto_approve_amount"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base provenance on triage threshold, got %+v", usRes.Steps["triage"].ParameterProvenance)
	}

	// 2. EU overlays (amount 1500 & riskScore 45 now auto-approved; tax 1.2 -> EUR; slot Guten Tag)
	euGraph, err := resolver.Resolve(root, engine.Scope{"region": "eu"}, lp.Overlays)
	if err != nil {
		t.Fatalf("resolve EU workflow graph: %v", err)
	}

	euRes, err := eng.Run(context.Background(), euGraph, json.RawMessage(`{
		"orderId": "ord-200",
		"customerEmail": "hans@example.de",
		"amount": 1500,
		"riskScore": 45,
		"region": "DE"
	}`))
	if err != nil {
		t.Fatalf("EU auto-approve workflow failed: %v", err)
	}
	if euRes.Output["route"] != "auto_approve" {
		t.Fatalf("expected EU auto_approve route, got %+v", euRes.Output)
	}
	if len(sentPayloads) != 2 || !strings.Contains(sentPayloads[1]["body"].(string), "Guten Tag") || !strings.Contains(sentPayloads[1]["body"].(string), "1800 EUR") {
		t.Fatalf("expected EU Guten Tag + 1800 EUR email body, got %+v", sentPayloads[1])
	}
	if euRes.Steps["triage"].ParameterProvenance["/spec/max_auto_approve_amount"].Overlay != "eu-limits@1.0.0" {
		t.Fatalf("expected eu-limits provenance on triage step, got %+v", euRes.Steps["triage"].ParameterProvenance)
	}
	if euRes.Steps["shape_order"].ParameterProvenance["/spec/taxMultiplier"].Overlay != "eu-mapping@1.0.0" {
		t.Fatalf("expected eu-mapping provenance on shape_order step, got %+v", euRes.Steps["shape_order"].ParameterProvenance)
	}
	if euRes.Steps["render_email"].ParameterProvenance["/spec/currency"].Overlay != "eu-template-vars@1.0.0" {
		t.Fatalf("expected eu-template-vars provenance on render_email step, got %+v", euRes.Steps["render_email"].ParameterProvenance)
	}
	if euRes.Steps["render_email"].SlotProvenance["/spec/slots/greeting"].Overlay != "eu-slots@1.0.0" {
		t.Fatalf("expected eu-slots slot provenance on render_email step, got %+v", euRes.Steps["render_email"].SlotProvenance)
	}

	// 3. Reject branch (riskScore > 85): shape_order -> render_email -> notify_customer all skipped; flag_review & summary run
	rejRes, err := eng.Run(context.Background(), usGraph, json.RawMessage(`{
		"orderId": "ord-300",
		"customerEmail": "risky@example.com",
		"amount": 50,
		"riskScore": 95,
		"region": "US"
	}`))
	if err != nil {
		t.Fatalf("reject branch workflow failed: %v", err)
	}
	if rejRes.Output["route"] != "reject" {
		t.Fatalf("expected reject route, got %+v", rejRes.Output)
	}
	if rejRes.Steps["shape_order"].SkipReason != workflow.SkipReasonWhenFalse ||
		rejRes.Steps["render_email"].SkipReason != workflow.SkipReasonDependencySkipped ||
		rejRes.Steps["notify_customer"].SkipReason != workflow.SkipReasonDependencySkipped {
		t.Fatalf("unexpected skip propagation on reject branch: shape=%+v render=%+v notify=%+v",
			rejRes.Steps["shape_order"], rejRes.Steps["render_email"], rejRes.Steps["notify_customer"])
	}
	if rejRes.Steps["flag_review"].Status != workflow.StatusCompleted || rejRes.Steps["summary"].Status != workflow.StatusCompleted {
		t.Fatalf("expected flag_review and summary completed on reject branch")
	}

	// 4. CLI `orphyl run --validate-only` and `--dry-run`
	binPath := filepath.Join(t.TempDir(), "orphyl")
	buildCmd := exec.Command("go", "build", "-o", binPath, "../../cmd/orphyl")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/orphyl failed: %v\n%s", err, out)
	}

	valCmd := exec.Command(binPath, "run", "--pack", packDir, "--root", root.String(), "--validate-only")
	if out, err := valCmd.CombinedOutput(); err != nil {
		t.Fatalf("orphyl run --validate-only failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), `"status": "valid"`) {
		t.Fatalf("unexpected validate-only output: %s", out)
	}

	dryCmd := exec.Command(binPath, "run", "--pack", packDir, "--root", root.String(), "--input", "-", "--dry-run")
	dryCmd.Stdin = bytes.NewBufferString(`{"orderId":"cli-1","customerEmail":"cli@example.com","amount":400,"riskScore":10,"region":"US"}`)
	out, err := dryCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("orphyl run --dry-run failed: %v\n%s", err, out)
	}
	var cliRes workflow.Result
	if err := json.Unmarshal(out, &cliRes); err != nil {
		t.Fatalf("unmarshal CLI dry-run output: %v\n%s", err, out)
	}
	if !cliRes.DryRun || cliRes.Steps["notify_customer"].Status != workflow.StatusDryRun {
		t.Fatalf("unexpected CLI dry-run result: %+v", cliRes)
	}
}
