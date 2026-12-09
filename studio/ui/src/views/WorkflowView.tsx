import { useEffect, useMemo, useState } from "react";
import {
  ArrowRight,
  CheckCircle2,
  FlaskConical,
  Play,
  SkipForward,
} from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { OverlayPicker } from "../components/OverlayPicker";
import { ProvenanceList } from "../components/ProvenanceList";
import { ScopeEditor } from "../components/ScopeEditor";
import { apiRequest } from "../lib/api";
import type {
  DefinitionItem,
  Scope,
  WorkflowRunResponse,
  WorkspaceResponse,
} from "../types/api";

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
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Workflow DAG Playground
        </h1>
        <p className="text-sm text-slate-500">
          Run multi-step workflow DAGs combining decisions, transforms,
          templates, actions, and computed sets in deterministic topological
          order with per-step outputs and provenance.
        </p>
      </div>

      <ErrorBanner kind="error" message={error} />

      <div className="grid grid-cols-1 gap-4 rounded-xl border border-slate-200 bg-white p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Workflow Definition
          </span>
          <select
            id="workflow-root"
            name="workflowRoot"
            value={root}
            onChange={(e) => setRoot(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 font-mono text-sm"
          >
            {candidates.map((d) => (
              <option key={d.ref} value={d.ref}>
                {d.ref}
                {isWorkflowDefinition(d) ? "" : " (non-workflow)"}
              </option>
            ))}
          </select>
        </label>

        <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

        <div className="flex flex-col items-start gap-2 lg:mt-5 lg:items-end">
          <button
            type="button"
            disabled={!root || loading}
            onClick={() => void runWorkflow()}
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800 disabled:opacity-50 lg:w-auto"
          >
            <Play className="h-4 w-4" />
            {loading ? "Running..." : "Run Workflow"}
          </button>
          <label className="flex cursor-pointer items-center gap-2 text-xs text-slate-600">
            <input
              id="workflow-dry-run"
              name="workflowDryRun"
              type="checkbox"
              checked={dryRun}
              onChange={(e) => setDryRun(e.target.checked)}
              className="h-3.5 w-3.5 accent-blue-700"
            />
            <span>Dry run (skip host action callbacks)</span>
          </label>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-slate-900">
              Runtime JSON Input
            </h2>
            <div className="flex flex-wrap gap-1">
              {PRESETS.map((preset) => (
                <button
                  key={preset.label}
                  type="button"
                  onClick={() =>
                    setInputText(JSON.stringify(preset.payload, null, 2))
                  }
                  className="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                >
                  {preset.label}
                </button>
              ))}
            </div>
          </div>
          <textarea
            id="workflow-input"
            name="workflowInput"
            rows={11}
            value={inputText}
            onChange={(e) => setInputText(e.target.value)}
            className="w-full rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs"
          />
          <OverlayPicker
            overlays={workspace.overlays}
            selectedOverlays={selectedOverlays}
            onToggle={toggleOverlay}
          />
        </div>

        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          {!result ? (
            <div className="py-12 text-center text-xs text-slate-500">
              Click <strong>Run Workflow</strong> to execute the DAG and inspect
              topological step outcomes, aggregated output, and provenance.
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-slate-900">
                  Workflow Outcome
                </h2>
                <div className="flex flex-wrap gap-1.5 text-xs">
                  <span
                    className={`rounded-full px-2.5 py-0.5 font-semibold ${
                      result.dryRun
                        ? "bg-amber-50 text-amber-800"
                        : "bg-emerald-50 text-emerald-700"
                    }`}
                  >
                    {result.dryRun ? "dryRun" : "live"}
                  </span>
                  <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 font-semibold text-emerald-700">
                    {completedCount} completed
                  </span>
                  {dryRunCount > 0 && (
                    <span className="rounded-full bg-amber-50 px-2.5 py-0.5 font-semibold text-amber-800">
                      {dryRunCount} dry_run
                    </span>
                  )}
                  {skippedCount > 0 && (
                    <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-semibold text-slate-600">
                      {skippedCount} skipped
                    </span>
                  )}
                </div>
              </div>

              <div>
                <div className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                  Topological Execution Order
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  {result.executionOrder.map((stepId, idx) => (
                    <div key={stepId} className="flex items-center gap-1.5">
                      {idx > 0 && (
                        <ArrowRight className="h-3 w-3 text-slate-400" />
                      )}
                      <span className="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 font-mono text-xs font-semibold text-slate-800">
                        {stepId}
                      </span>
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
        </div>
      </div>

      {result && (
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="mb-3 text-sm font-semibold text-slate-900">
            DAG Step Execution Trace ({orderedSteps.length})
          </h2>
          <div className="flex flex-col gap-3">
            {orderedSteps.map((step, idx) => {
              const isCompleted = step.status === "completed";
              const isDry = step.status === "dry_run";
              const isSkipped = step.status === "skipped";
              const containerStyle = isCompleted
                ? "border-emerald-200 bg-emerald-50/30"
                : isDry
                  ? "border-amber-200 bg-amber-50/40"
                  : "border-slate-200 bg-slate-50/60";

              return (
                <div key={step.id} className={`rounded-lg border p-3 ${containerStyle}`}>
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      {isCompleted && (
                        <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                      )}
                      {isDry && (
                        <FlaskConical className="h-4 w-4 text-amber-600" />
                      )}
                      {isSkipped && (
                        <SkipForward className="h-4 w-4 text-slate-400" />
                      )}
                      <span className="font-mono text-[11px] font-semibold text-slate-400">
                        #{idx + 1}
                      </span>
                      <code className="text-xs font-bold text-slate-900">
                        {step.id}
                      </code>
                      <span className="rounded bg-slate-200/80 px-2 py-0.5 font-mono text-[11px] font-semibold text-slate-700">
                        {step.type}
                      </span>
                      {step.targetRef && (
                        <code className="text-[11px] text-slate-600">
                          {step.targetRef.kind}/{step.targetRef.id}@
                          {step.targetRef.version}
                        </code>
                      )}
                      {step.action && (
                        <code className="rounded bg-blue-50 px-2 py-0.5 text-[11px] font-semibold text-blue-700">
                          action: {step.action}
                        </code>
                      )}
                    </div>
                    <div className="flex items-center gap-1.5">
                      {step.skipReason && (
                        <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[10px] font-semibold text-slate-600">
                          {step.skipReason}
                        </span>
                      )}
                      <span
                        className={`rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase ${
                          isCompleted
                            ? "bg-emerald-100 text-emerald-800"
                            : isDry
                              ? "bg-amber-100 text-amber-800"
                              : "bg-slate-200 text-slate-700"
                        }`}
                      >
                        {step.status}
                      </span>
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
          </div>
        </div>
      )}
    </div>
  );
}
