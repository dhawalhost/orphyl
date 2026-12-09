import { useEffect, useMemo, useState } from "react";
import { CheckCircle2, Play, SkipForward } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { OverlayPicker } from "../components/OverlayPicker";
import { ProvenanceList } from "../components/ProvenanceList";
import { ScopeEditor } from "../components/ScopeEditor";
import { apiRequest } from "../lib/api";
import type {
  DefinitionItem,
  Scope,
  TransformExecuteResponse,
  WorkspaceResponse,
} from "../types/api";

interface TransformViewProps {
  workspace: WorkspaceResponse;
}

export function isTransformDefinition(d: DefinitionItem): boolean {
  if (d.kind === "transform_pipeline") return true;
  const spec = d.definition.spec;
  if (typeof spec !== "object" || spec === null || !Array.isArray(spec.steps)) {
    return false;
  }
  const first = spec.steps[0] as Record<string, unknown> | undefined;
  return Boolean(
    first && typeof first.op === "string" && typeof first.type !== "string",
  );
}

const DEFAULT_INPUT = JSON.stringify(
  {
    order: { id: "ord-901" },
    customer: { email: "  ALICE@Example.com " },
    items: [
      { sku: "gpu-1", qty: 2, unitPrice: 100 },
      { sku: "freebie", qty: 0, unitPrice: 0 },
    ],
  },
  null,
  2,
);

export function TransformView({ workspace }: TransformViewProps) {
  const candidates = useMemo(() => {
    const matchingDefs = workspace.definitions.filter(isTransformDefinition);
    return matchingDefs.length > 0 ? matchingDefs : workspace.definitions;
  }, [workspace.definitions]);

  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [inputText, setInputText] = useState(DEFAULT_INPUT);
  const [result, setResult] = useState<TransformExecuteResponse | null>(null);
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

  async function runExecute() {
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
      const res = await apiRequest<TransformExecuteResponse>(
        "/api/v1/transforms/execute",
        {
          method: "POST",
          body: JSON.stringify({
            root,
            scope,
            overlayKeys: selectedOverlays,
            input: parsedInput,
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

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Transform Pipeline Playground
        </h1>
        <p className="text-sm text-slate-500">
          Execute declarative JSON-to-JSON transform pipelines against runtime
          inputs and inspect per-step execution traces and parameter provenance.
        </p>
      </div>

      <ErrorBanner kind="error" message={error} />

      <div className="grid grid-cols-1 gap-4 rounded-xl border border-slate-200 bg-white p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Transform Pipeline Definition
          </span>
          <select
            id="transform-root"
            name="transformRoot"
            value={root}
            onChange={(e) => setRoot(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 font-mono text-sm"
          >
            {candidates.map((d) => (
              <option key={d.ref} value={d.ref}>
                {d.ref}
                {isTransformDefinition(d) ? "" : " (non-pipeline)"}
              </option>
            ))}
          </select>
        </label>

        <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

        <button
          type="button"
          disabled={!root || loading}
          onClick={() => void runExecute()}
          className="mt-5 inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800 disabled:opacity-50"
        >
          <Play className="h-4 w-4" />
          {loading ? "Executing..." : "Execute"}
        </button>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="text-sm font-semibold text-slate-900">
            Runtime JSON Input
          </h2>
          <textarea
            id="transform-input"
            name="transformInput"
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
              Click <strong>Execute</strong> to inspect transformed JSON output,
              parameter provenance, and step execution trace.
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-slate-900">
                  Transform Outcome
                </h2>
                <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono text-xs font-semibold text-slate-700">
                  mode: {result.mode}
                </span>
              </div>

              <JsonCodeBox
                title="Output"
                value={result.output ?? {}}
                downloadName="transform-output.json"
                maxHeightClass="max-h-72"
              />

              <ProvenanceList
                title="Parameter Provenance Used in Transform"
                provenance={result.parameterProvenance}
              />
            </>
          )}
        </div>
      </div>

      {result && (
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="mb-3 text-sm font-semibold text-slate-900">
            Step Execution Trace ({result.trace.length})
          </h2>
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 text-[11px] uppercase text-slate-500">
                  <th className="py-1.5 pr-3">Step ID</th>
                  <th className="py-1.5 pr-3">Op</th>
                  <th className="py-1.5 pr-3">Target</th>
                  <th className="py-1.5 pr-3">Items</th>
                  <th className="py-1.5 pr-3">Params</th>
                  <th className="py-1.5">Status</th>
                </tr>
              </thead>
              <tbody>
                {result.trace.map((st) => (
                  <tr
                    key={st.stepId}
                    className="border-b border-slate-100 font-mono"
                  >
                    <td className="py-2 pr-3 font-semibold text-slate-900">
                      {st.stepId}
                    </td>
                    <td className="py-2 pr-3">
                      <span className="rounded bg-slate-100 px-2 py-0.5 text-[11px] font-semibold text-slate-700">
                        {st.op}
                      </span>
                    </td>
                    <td className="py-2 pr-3 text-slate-700">
                      {st.target || "/"}
                    </td>
                    <td className="py-2 pr-3 text-slate-600">
                      {st.itemsIn !== undefined || st.itemsOut !== undefined
                        ? `${st.itemsIn ?? 0} → ${st.itemsOut ?? 0}`
                        : "-"}
                    </td>
                    <td className="py-2 pr-3 text-slate-600">
                      {st.paramPaths && st.paramPaths.length > 0
                        ? st.paramPaths.join(", ")
                        : "-"}
                    </td>
                    <td className="py-2">
                      {st.skipped ? (
                        <span className="inline-flex items-center gap-1 rounded-full bg-slate-200 px-2 py-0.5 text-[10px] font-semibold text-slate-700">
                          <SkipForward className="h-3 w-3" />
                          SKIPPED
                        </span>
                      ) : st.applied ? (
                        <span className="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-[10px] font-semibold text-emerald-800">
                          <CheckCircle2 className="h-3 w-3" />
                          APPLIED
                        </span>
                      ) : (
                        <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-semibold text-slate-600">
                          NO-OP
                        </span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
