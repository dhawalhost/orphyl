import { useEffect, useState } from "react";
import { CheckCircle2, Play, XCircle } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { apiRequest } from "../lib/api";
import type {
  DecisionEvaluateResponse,
  DefinitionItem,
  WorkspaceResponse,
} from "../types/api";

interface DecisionViewProps {
  workspace: WorkspaceResponse;
}

function isDecisionDefinition(d: DefinitionItem): boolean {
  const spec = d.definition.spec;
  return (
    typeof spec === "object" &&
    spec !== null &&
    Array.isArray(spec.rules) &&
    typeof spec.hitPolicy === "string"
  );
}

export function DecisionView({ workspace }: DecisionViewProps) {
  const decisionDefs = workspace.definitions.filter(isDecisionDefinition);
  const candidates =
    decisionDefs.length > 0 ? decisionDefs : workspace.definitions;

  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [tenant, setTenant] = useState("");
  const [env, setEnv] = useState("");
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [inputText, setInputText] = useState(
    JSON.stringify(
      {
        amount: 2500,
        risk_score: 40,
        region: "us",
        verified: true,
      },
      null,
      2,
    ),
  );
  const [result, setResult] = useState<DecisionEvaluateResponse | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!root && candidates.length > 0) {
      setRoot(candidates[0].ref);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workspace.definitions.length]);

  function toggleOverlay(key: string, ovTenant?: string, ovEnv?: string) {
    setSelectedOverlays((prev) => {
      if (prev.includes(key)) {
        return prev.filter((k) => k !== key);
      }
      if (!tenant && ovTenant) setTenant(ovTenant);
      if (!env && ovEnv) setEnv(ovEnv);
      return [...prev, key];
    });
  }

  async function runEvaluate() {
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
      const res = await apiRequest<DecisionEvaluateResponse>(
        "/api/v1/decisions/evaluate",
        {
          method: "POST",
          body: JSON.stringify({
            root,
            scope: {
              tenant: tenant.trim() || undefined,
              environment: env.trim() || undefined,
            },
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

  const provEntries = Object.entries(result?.parameterProvenance ?? {}).sort(
    ([a], [b]) => a.localeCompare(b),
  );

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Decision Playground
        </h1>
        <p className="text-sm text-slate-500">
          Evaluate resolved decision tables against runtime JSON inputs and
          inspect rule traces linked directly back to Orphyl parameter
          provenance.
        </p>
      </div>

      <ErrorBanner kind="error" message={error} />

      <div className="grid grid-cols-1 gap-3 rounded-xl border border-slate-200 bg-white p-4 sm:grid-cols-[1.5fr_1fr_1fr_auto] sm:items-end">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Decision Table Definition
          </span>
          <select
            value={root}
            onChange={(e) => setRoot(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          >
            {candidates.map((d) => (
              <option key={d.ref} value={d.ref}>
                {d.ref}
                {isDecisionDefinition(d) ? "" : " (non-table)"}
              </option>
            ))}
          </select>
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Tenant Scope
          </span>
          <input
            type="text"
            value={tenant}
            onChange={(e) => setTenant(e.target.value)}
            placeholder="e.g. enterprise"
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm"
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Environment Scope
          </span>
          <input
            type="text"
            value={env}
            onChange={(e) => setEnv(e.target.value)}
            placeholder="e.g. prod"
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm"
          />
        </label>

        <button
          type="button"
          disabled={!root || loading}
          onClick={() => void runEvaluate()}
          className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800 disabled:opacity-50"
        >
          <Play className="h-4 w-4" />
          {loading ? "Evaluating..." : "Evaluate"}
        </button>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="text-sm font-semibold text-slate-900">
            Runtime JSON Input
          </h2>
          <textarea
            rows={10}
            value={inputText}
            onChange={(e) => setInputText(e.target.value)}
            className="w-full rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs"
          />
          <div>
            <div className="mb-2 text-xs font-semibold text-slate-600">
              Explicit Overlays in Workspace
            </div>
            {workspace.overlays.length === 0 ? (
              <p className="text-xs text-slate-500">
                No overlays loaded in workspace.
              </p>
            ) : (
              <div className="flex flex-col gap-1.5">
                {workspace.overlays.map((o) => (
                  <label
                    key={o.key}
                    className="flex cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 p-2 text-xs"
                  >
                    <input
                      type="checkbox"
                      checked={selectedOverlays.includes(o.key)}
                      onChange={() =>
                        toggleOverlay(
                          o.key,
                          o.scope.tenant,
                          o.scope.environment,
                        )
                      }
                      className="h-4 w-4 accent-blue-700"
                    />
                    <code className="font-semibold text-slate-800">{o.key}</code>
                    <span className="text-slate-500">
                      → {o.target.kind}/{o.target.id}@{o.target.version}
                    </span>
                  </label>
                ))}
              </div>
            )}
          </div>
        </div>

        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          {!result ? (
            <div className="py-12 text-center text-xs text-slate-500">
              Click <strong>Evaluate</strong> to inspect decision outcome,
              parameter provenance, and rule trace.
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-slate-900">
                  Decision Outcome
                </h2>
                <div className="flex flex-wrap gap-1.5 text-xs">
                  <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono font-semibold text-slate-700">
                    hitPolicy: {result.hitPolicy}
                  </span>
                  {result.usedDefault ? (
                    <span className="rounded-full bg-amber-50 px-2.5 py-0.5 font-semibold text-amber-800">
                      defaultOutput
                    </span>
                  ) : result.matched ? (
                    <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 font-semibold text-emerald-700">
                      matched: {result.matchedRuleIds.join(", ")}
                    </span>
                  ) : (
                    <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-semibold text-slate-600">
                      no match
                    </span>
                  )}
                </div>
              </div>

              <JsonCodeBox
                title={result.hitPolicy === "collect" ? "Outputs" : "Output"}
                value={
                  result.hitPolicy === "collect"
                    ? result.outputs ?? []
                    : result.output ?? null
                }
                maxHeightClass="max-h-56"
              />

              {provEntries.length > 0 && (
                <div>
                  <h3 className="mb-2 text-xs font-semibold uppercase tracking-wide text-slate-500">
                    Parameter Provenance Used in Decision
                  </h3>
                  <div className="flex flex-col gap-1.5">
                    {provEntries.map(([path, p]) => {
                      const isOv = p.source === "overlay";
                      return (
                        <div
                          key={path}
                          className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs"
                        >
                          <code className="text-slate-800">{path}</code>
                          <span
                            className={`rounded-full px-2 py-0.5 font-mono font-semibold ${
                              isOv
                                ? "bg-blue-50 text-blue-700"
                                : "bg-slate-200 text-slate-700"
                            }`}
                          >
                            {isOv
                              ? `${p.overlay}${p.tenant ? ` tenant=${p.tenant}` : ""}`
                              : `base: ${p.definition}`}
                          </span>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      </div>

      {result && (
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="mb-3 text-sm font-semibold text-slate-900">
            Rule Evaluation Trace
          </h2>
          <div className="flex flex-col gap-3">
            {result.trace.map((rt) => (
              <div
                key={rt.ruleId}
                className={`rounded-lg border p-3 ${
                  rt.matched
                    ? "border-emerald-200 bg-emerald-50/40"
                    : "border-slate-200 bg-slate-50/50"
                }`}
              >
                <div className="mb-2 flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    {rt.matched ? (
                      <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                    ) : (
                      <XCircle className="h-4 w-4 text-slate-400" />
                    )}
                    <code className="text-xs font-bold text-slate-900">
                      {rt.ruleId}
                    </code>
                  </div>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                      rt.matched
                        ? "bg-emerald-100 text-emerald-800"
                        : "bg-slate-200 text-slate-600"
                    }`}
                  >
                    {rt.matched ? "MATCHED" : "SKIPPED / FALSE"}
                  </span>
                </div>
                <table className="w-full border-collapse text-left text-xs">
                  <thead>
                    <tr className="border-b border-slate-200 text-[11px] uppercase text-slate-500">
                      <th className="py-1 pr-2">Field</th>
                      <th className="py-1 pr-2">Op</th>
                      <th className="py-1 pr-2">Actual</th>
                      <th className="py-1 pr-2">Expected</th>
                      <th className="py-1 pr-2">Source</th>
                      <th className="py-1">Result</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rt.conditions.map((c, idx) => (
                      <tr key={idx} className="border-b border-slate-100 font-mono">
                        <td className="py-1.5 pr-2">{c.field}</td>
                        <td className="py-1.5 pr-2">{c.op}</td>
                        <td className="py-1.5 pr-2">
                          {c.missing ? "(missing)" : JSON.stringify(c.actual)}
                        </td>
                        <td className="py-1.5 pr-2">
                          {c.expected !== undefined ? JSON.stringify(c.expected) : "-"}
                        </td>
                        <td className="py-1.5 pr-2">
                          {c.paramSource ? (
                            <span
                              className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                                c.paramSource.source === "overlay"
                                  ? "bg-blue-50 text-blue-700"
                                  : "bg-slate-100 text-slate-600"
                              }`}
                            >
                              {c.paramPath}: {c.paramSource.source}
                            </span>
                          ) : (
                            "literal"
                          )}
                        </td>
                        <td className="py-1.5">
                          <span
                            className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                              c.passed
                                ? "bg-emerald-100 text-emerald-800"
                                : "bg-red-50 text-red-700"
                            }`}
                          >
                            {c.passed ? "PASS" : "FAIL"}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
