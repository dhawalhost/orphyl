import { useEffect, useMemo, useState } from "react";
import {
  ArrowRight,
  CheckCircle2,
  FlaskConical,
  GitBranch,
  Play,
  SkipForward,
} from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { OverlayPicker } from "@/components/OverlayPicker";
import { ProvenanceList } from "@/components/ProvenanceList";
import { ScopeEditor } from "@/components/ScopeEditor";
import { EmptyState } from "@/components/layout/EmptyState";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { apiRequest } from "@/lib/api";
import { cn } from "@/lib/utils";
import type {
  DefinitionItem,
  Scope,
  WorkflowRunResponse,
  WorkspaceResponse,
} from "@/types/api";

interface WorkflowViewProps {
  workspace: WorkspaceResponse;
}

export function isWorkflowDefinition(d: DefinitionItem): boolean {
  if (d.kind === "workflow_spec") return true;
  const spec = d.definition.spec;
  if (
    typeof spec !== "object" ||
    spec === null ||
    !Array.isArray(spec.steps) ||
    spec.steps.length === 0
  ) {
    return false;
  }
  const first = spec.steps[0] as Record<string, unknown> | undefined;
  return Boolean(first && typeof first.type === "string");
}

const PRESETS: Array<{ label: string; payload: Record<string, unknown> }> = [
  {
    label: "Auto-Approve",
    payload: {
      orderId: "ord-100",
      customerEmail: "alice@example.com",
      amount: 500,
      riskScore: 20,
      region: "US",
    },
  },
  {
    label: "EU High-Value",
    payload: {
      orderId: "ord-eu-1",
      customerEmail: "hans@example.de",
      amount: 1500,
      riskScore: 45,
      region: "DE",
    },
  },
  {
    label: "Manual Review",
    payload: {
      orderId: "ord-200",
      customerEmail: "bob@example.com",
      amount: 5000,
      riskScore: 10,
      region: "US",
    },
  },
  {
    label: "High-Risk Reject",
    payload: {
      orderId: "ord-300",
      customerEmail: "risky@example.com",
      amount: 50,
      riskScore: 95,
      region: "US",
    },
  },
];

export function WorkflowView({ workspace }: WorkflowViewProps) {
  const candidates = useMemo(() => {
    const matchingDefs = workspace.definitions.filter(isWorkflowDefinition);
    return matchingDefs.length > 0 ? matchingDefs : workspace.definitions;
  }, [workspace.definitions]);

  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [dryRun, setDryRun] = useState(true);
  const [inputText, setInputText] = useState(
    JSON.stringify(PRESETS[0].payload, null, 2),
  );
  const [result, setResult] = useState<WorkflowRunResponse | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!candidates.some((d) => d.ref === root)) {
      setRoot(candidates[0]?.ref ?? "");
    }
  }, [candidates, root]);

  useEffect(() => {
    const valid = new Set(workspace.overlays.map((o) => o.key));
    setSelectedOverlays((prev) => {
      const next = prev.filter((k) => valid.has(k));
      return next.length === prev.length ? prev : next;
    });
  }, [workspace.overlays]);

  function toggleOverlay(key: string, ovScope?: Scope) {
    const alreadySelected = selectedOverlays.includes(key);
    setSelectedOverlays((prev) =>
      alreadySelected ? prev.filter((k) => k !== key) : [...prev, key],
    );
    if (!alreadySelected && ovScope) {
      setScope((cur) => {
        const next = { ...cur };
        for (const [k, v] of Object.entries(ovScope)) {
          if (!next[k] && v) next[k] = v;
        }
        return next;
      });
    }
  }

  async function runWorkflow() {
    setError("");
    let parsedInput: unknown;
    try {
      parsedInput = JSON.parse(inputText);
    } catch (err) {
      setError(
        `Invalid JSON input: ${err instanceof Error ? err.message : String(err)}`,
      );
      return;
    }

    setLoading(true);
    try {
      const res = await apiRequest<WorkflowRunResponse>(
        "/api/v1/workflows/run",
        {
          method: "POST",
          body: JSON.stringify({
            root,
            scope,
            overlayKeys: selectedOverlays,
            input: parsedInput,
            dryRun,
          }),
        },
      );
      setResult(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  const orderedSteps = (result?.executionOrder ?? [])
    .map((id) => result?.steps[id])
    .filter((s): s is NonNullable<typeof s> => Boolean(s));

  const completedCount = orderedSteps.filter(
    (s) => s.status === "completed",
  ).length;
  const dryRunCount = orderedSteps.filter((s) => s.status === "dry_run").length;
  const skippedCount = orderedSteps.filter((s) => s.status === "skipped").length;

  return (
    <div className="flex flex-col gap-5">
      <PageHeader
        headingAs="h1"
        title="Workflow DAG Playground"
        description="Run multi-step workflow DAGs combining decisions, transforms, templates, actions, and computed sets in deterministic topological order with per-step outputs and provenance."
      />

      <ErrorBanner kind="error" message={error} />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="workflow-root">Workflow Definition</Label>
            <NativeSelect
              id="workflow-root"
              name="workflowRoot"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
              className="font-mono"
            >
              {candidates.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref}
                  {isWorkflowDefinition(d) ? "" : " (non-workflow)"}
                </option>
              ))}
            </NativeSelect>
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

          <div className="flex flex-col items-start gap-2.5 lg:mt-5 lg:items-end">
            <Button
              type="button"
              disabled={!root || loading}
              onClick={() => void runWorkflow()}
              className="w-full lg:w-auto"
            >
              <Play className="h-4 w-4" />
              {loading ? "Running..." : "Run Workflow"}
            </Button>
            <label
              htmlFor="workflow-dry-run"
              className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground"
            >
              <Switch
                id="workflow-dry-run"
                checked={dryRun}
                onCheckedChange={setDryRun}
              />
              <span>Dry run (skip host action callbacks)</span>
            </label>
          </div>
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <CardTitle className="text-sm">Runtime JSON Input</CardTitle>
              <div className="flex flex-wrap gap-1">
                {PRESETS.map((preset) => (
                  <Button
                    key={preset.label}
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={() =>
                      setInputText(JSON.stringify(preset.payload, null, 2))
                    }
                  >
                    {preset.label}
                  </Button>
                ))}
              </div>
            </div>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <Textarea
              id="workflow-input"
              name="workflowInput"
              rows={11}
              mono
              value={inputText}
              onChange={(e) => setInputText(e.target.value)}
              className="bg-surface-subtle text-xs"
            />
            <OverlayPicker
              overlays={workspace.overlays}
              selectedOverlays={selectedOverlays}
              onToggle={toggleOverlay}
            />
          </CardContent>
        </Card>

        <Card>
          <CardContent className="flex flex-col gap-3 p-4">
            {!result ? (
              <EmptyState
                icon={<GitBranch className="h-5 w-5" />}
                title="No workflow run yet"
                description="Click Run Workflow to execute the DAG and inspect topological step outcomes, aggregated output, and provenance."
              />
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-foreground">
                    Workflow Outcome
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    <Badge variant={result.dryRun ? "warning" : "success"}>
                      {result.dryRun ? "dryRun" : "live"}
                    </Badge>
                    <Badge variant="success">
                      {completedCount} completed
                    </Badge>
                    {dryRunCount > 0 && (
                      <Badge variant="warning">{dryRunCount} dry_run</Badge>
                    )}
                    {skippedCount > 0 && (
                      <Badge variant="outline">{skippedCount} skipped</Badge>
                    )}
                  </div>
                </div>

                <div>
                  <div className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                    Topological Execution Order
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {result.executionOrder.map((stepId, idx) => (
                      <div key={stepId} className="flex items-center gap-1.5">
                        {idx > 0 && (
                          <ArrowRight className="h-3 w-3 text-muted-foreground" />
                        )}
                        <Badge variant="mono" className="px-2 py-0.5 text-xs">
                          {stepId}
                        </Badge>
                      </div>
                    ))}
                  </div>
                </div>

                <JsonCodeBox
                  title="Workflow Output"
                  value={result.output ?? null}
                  downloadName="workflow-output.json"
                  maxHeightClass="max-h-64"
                />

                <ProvenanceList
                  title="Workflow Parameter Provenance"
                  provenance={result.parameterProvenance}
                />
              </>
            )}
          </CardContent>
        </Card>
      </div>

      {result && (
        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm">
              DAG Step Execution Trace ({orderedSteps.length})
            </CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            {orderedSteps.map((step, idx) => {
              const isCompleted = step.status === "completed";
              const isDry = step.status === "dry_run";
              const isSkipped = step.status === "skipped";
              const containerStyle = isCompleted
                ? "border-emerald-500/30 bg-emerald-500/5"
                : isDry
                  ? "border-amber-500/30 bg-amber-500/5"
                  : "border-border bg-surface-subtle";

              return (
                <div
                  key={step.id}
                  className={cn("rounded-lg border p-3", containerStyle)}
                >
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      {isCompleted && (
                        <CheckCircle2 className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                      )}
                      {isDry && (
                        <FlaskConical className="h-4 w-4 text-amber-600 dark:text-amber-400" />
                      )}
                      {isSkipped && (
                        <SkipForward className="h-4 w-4 text-muted-foreground" />
                      )}
                      <span className="font-mono text-[11px] font-semibold text-muted-foreground">
                        #{idx + 1}
                      </span>
                      <code className="text-xs font-bold text-foreground">
                        {step.id}
                      </code>
                      <Badge variant="mono">{step.type}</Badge>
                      {step.targetRef && (
                        <code className="text-[11px] text-muted-foreground">
                          {step.targetRef.kind}/{step.targetRef.id}@
                          {step.targetRef.version}
                        </code>
                      )}
                      {step.action && (
                        <Badge variant="brand">action: {step.action}</Badge>
                      )}
                    </div>
                    <div className="flex items-center gap-1.5">
                      {step.skipReason && (
                        <Badge variant="mono">{step.skipReason}</Badge>
                      )}
                      <Badge
                        variant={
                          isCompleted
                            ? "success"
                            : isDry
                              ? "warning"
                              : "outline"
                        }
                        className="uppercase"
                      >
                        {step.status}
                      </Badge>
                    </div>
                  </div>

                  {step.output !== undefined && (
                    <div className="mb-2">
                      <JsonCodeBox
                        title="Step Output"
                        value={step.output}
                        maxHeightClass="max-h-48"
                      />
                    </div>
                  )}

                  <div className="flex flex-col gap-2">
                    <ProvenanceList
                      title="Slot Provenance"
                      provenance={step.slotProvenance}
                      compact
                    />
                    <ProvenanceList
                      title="Step Parameter Provenance"
                      provenance={step.parameterProvenance}
                      compact
                    />
                  </div>
                </div>
              );
            })}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
