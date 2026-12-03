import { useEffect, useState } from "react";
import { Play } from "lucide-react";
import { DagGraph } from "../components/DagGraph";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { apiRequest } from "../lib/api";
import type {
  GraphResponse,
  ResolveResponse,
  WorkspaceResponse,
} from "../types/api";

interface ResolveViewProps {
  workspace: WorkspaceResponse;
}

export function ResolveView({ workspace }: ResolveViewProps) {
  const defaultRoot =
    workspace.definitions[workspace.definitions.length - 1]?.ref ?? "";
  const [root, setRoot] = useState(defaultRoot);
  const [tenant, setTenant] = useState("");
  const [env, setEnv] = useState("");
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [graph, setGraph] = useState<GraphResponse | null>(null);
  const [resolveRes, setResolveRes] = useState<ResolveResponse | null>(null);
  const [selectedNode, setSelectedNode] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!root && workspace.definitions.length > 0) {
      setRoot(workspace.definitions[workspace.definitions.length - 1].ref);
    } else if (root && !workspace.definitions.some((d) => d.ref === root)) {
      setRoot(workspace.definitions[0]?.ref ?? "");
    }
  }, [workspace.definitions, root]);

  async function runResolve(targetRoot = root) {
    if (!targetRoot) return;
    setError("");
    setLoading(true);
    try {
      const [gData, rData] = await Promise.all([
        apiRequest<GraphResponse>(
          `/api/v1/graph?root=${encodeURIComponent(targetRoot)}`,
        ),
        apiRequest<ResolveResponse>("/api/v1/resolve", {
          method: "POST",
          body: JSON.stringify({
            root: targetRoot,
            scope: {
              tenant: tenant.trim() || undefined,
              environment: env.trim() || undefined,
            },
            overlayKeys: selectedOverlays,
          }),
        }),
      ]);
      setGraph(gData);
      setResolveRes(rData);
      const keys = Object.keys(rData.resolved.definitions ?? {}).sort();
      setSelectedNode((prev) => (prev && keys.includes(prev) ? prev : targetRoot));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    if (root) {
      void runResolve(root);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [root]);

  function toggleOverlay(key: string, ovTenant?: string, ovEnv?: string) {
    setSelectedOverlays((prev) => {
      const exists = prev.includes(key);
      if (!exists) {
        if (!tenant && ovTenant) setTenant(ovTenant);
        if (!env && ovEnv) setEnv(ovEnv);
        return [...prev, key];
      }
      return prev.filter((k) => k !== key);
    });
  }

  const resolvedDefs = resolveRes?.resolved.definitions ?? {};
  const nodeKeys = Object.keys(resolvedDefs).sort();
  const activeNode = resolvedDefs[selectedNode];
  const provKeys = Object.keys(activeNode?.provenance ?? {}).sort();
  const diff = resolveRes?.diff;

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Graph, Resolution &amp; Provenance
        </h1>
        <p className="text-sm text-slate-500">
          Inspect exact-version DAG edges, compose non-stacking tenant/environment
          overlays, and audit RFC 6901 leaf provenance.
        </p>
      </div>

      <ErrorBanner kind="error" message={error} />

      <div className="grid grid-cols-1 gap-3 rounded-xl border border-slate-200 bg-white p-4 sm:grid-cols-[1.5fr_1fr_1fr_auto] sm:items-end">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Root Definition
          </span>
          <select
            value={root}
            onChange={(e) => setRoot(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm"
          >
            {workspace.definitions.map((d) => (
              <option key={d.ref} value={d.ref}>
                {d.ref} (kindVersion {d.kindVersion})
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
            placeholder="e.g. enterprise, beta"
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
            placeholder="e.g. prod, staging"
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm"
          />
        </label>

        <button
          type="button"
          onClick={() => void runResolve()}
          disabled={loading}
          className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800 disabled:opacity-50"
        >
          <Play className="h-4 w-4" />
          {loading ? "Resolving..." : "Resolve Graph"}
        </button>
      </div>

      <div className="rounded-xl border border-slate-200 bg-white p-4">
        <div className="mb-2.5 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-slate-900">
            Explicit Overlays in Workspace
          </h2>
          <span className="text-xs text-slate-500">
            At most 1 overlay per target definition
          </span>
        </div>
        {workspace.overlays.length === 0 ? (
          <p className="text-xs text-slate-500">
            No overlays loaded. Use Overlay Builder to author one.
          </p>
        ) : (
          <div className="grid grid-cols-1 gap-2 md:grid-cols-2 lg:grid-cols-3">
            {workspace.overlays.map((o) => {
              const targetStr = `${o.target.kind}/${o.target.id}@${o.target.version}`;
              const scopeParts: string[] = [];
              if (o.scope.tenant) scopeParts.push(`tenant=${o.scope.tenant}`);
              if (o.scope.environment) {
                scopeParts.push(`env=${o.scope.environment}`);
              }
              return (
                <label
                  key={o.key}
                  className="flex cursor-pointer items-start gap-2.5 rounded-lg border border-slate-200 bg-slate-50 p-2.5 hover:bg-slate-100/70"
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
                    className="mt-0.5 h-4 w-4 accent-blue-700"
                  />
                  <div className="min-w-0">
                    <div className="truncate font-mono text-xs font-semibold text-slate-800">
                      {o.key}
                    </div>
                    <div className="truncate text-xs text-slate-500">
                      target: <span className="font-mono">{targetStr}</span> |{" "}
                      {scopeParts.join(", ")}
                    </div>
                  </div>
                </label>
              );
            })}
          </div>
        )}
      </div>

      <div className="rounded-xl border border-slate-200 bg-white p-4">
        <div className="mb-2 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-slate-900">
            Dependency Graph (DAG)
          </h2>
          {graph && (
            <span className="text-xs text-slate-500">
              {Object.keys(graph.edges).length} nodes • topological dependencies:{" "}
              {graph.dependencies.length}
            </span>
          )}
        </div>
        <DagGraph
          graph={graph}
          resolved={resolveRes?.resolved ?? null}
          selectedNode={selectedNode}
          onSelectNode={setSelectedNode}
        />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <div className="mb-2 flex items-center justify-between gap-2">
            <span className="text-xs font-semibold uppercase tracking-wide text-slate-500">
              Inspecting Node
            </span>
            <select
              value={selectedNode}
              onChange={(e) => setSelectedNode(e.target.value)}
              className="rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-mono"
            >
              {nodeKeys.map((k) => (
                <option key={k} value={k}>
                  {k}
                </option>
              ))}
            </select>
          </div>
          {activeNode ? (
            <JsonCodeBox
              title="Effective Definition Spec"
              value={activeNode.definition.spec}
              downloadName={`${activeNode.definition.metadata.id}_v${activeNode.definition.metadata.version}_resolved.json`}
            />
          ) : (
            <div className="text-xs text-slate-500">No node selected.</div>
          )}
        </div>

        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="mb-3 text-sm font-semibold text-slate-900">
            Leaf Provenance (RFC 6901)
          </h2>
          <div className="max-h-96 overflow-auto">
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50 text-[11px] uppercase text-slate-500">
                  <th className="px-2.5 py-2">Pointer</th>
                  <th className="px-2.5 py-2">Source</th>
                  <th className="px-2.5 py-2">Attribution</th>
                </tr>
              </thead>
              <tbody>
                {provKeys.map((ptr) => {
                  const p = activeNode!.provenance[ptr];
                  const isOv = p.source === "overlay";
                  const attr = isOv
                    ? `${p.overlay ?? ""}${p.tenant ? ` tenant=${p.tenant}` : ""}${p.environment ? ` env=${p.environment}` : ""}`
                    : p.definition ?? "";
                  return (
                    <tr key={ptr} className="border-b border-slate-100">
                      <td className="px-2.5 py-2 font-mono">{ptr}</td>
                      <td className="px-2.5 py-2">
                        <span
                          className={`inline-block rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                            isOv
                              ? "bg-blue-50 text-blue-700"
                              : "bg-slate-100 text-slate-600"
                          }`}
                        >
                          {p.source}
                        </span>
                      </td>
                      <td className="px-2.5 py-2 font-mono text-slate-600">
                        {attr}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <div className="rounded-xl border border-slate-200 bg-white p-4">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-slate-900">
            Graph Diff vs. Base
          </h2>
          <span
            className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${
              diff?.changed
                ? "bg-blue-50 text-blue-700"
                : "bg-slate-100 text-slate-600"
            }`}
          >
            {diff?.changed
              ? `${diff.nodes.length} Node(s) Modified`
              : "Unchanged vs Base"}
          </span>
        </div>
        {!diff?.changed ? (
          <p className="text-xs text-slate-500">
            Effective graph matches base snapshots (no overlay differences).
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50 text-[11px] uppercase text-slate-500">
                  <th className="px-2.5 py-2">Node</th>
                  <th className="px-2.5 py-2">Pointer</th>
                  <th className="px-2.5 py-2">Op</th>
                  <th className="px-2.5 py-2">Before</th>
                  <th className="px-2.5 py-2">After</th>
                </tr>
              </thead>
              <tbody>
                {diff.nodes.flatMap((n) =>
                  (n.fieldChanges ?? []).map((fc) => (
                    <tr key={`${n.key}:${fc.path}`} className="border-b border-slate-100">
                      <td className="px-2.5 py-2 font-mono">{n.key}</td>
                      <td className="px-2.5 py-2 font-mono">{fc.path}</td>
                      <td className="px-2.5 py-2">
                        <span className="rounded-full bg-blue-50 px-2 py-0.5 text-[11px] font-semibold text-blue-700">
                          {fc.op}
                        </span>
                      </td>
                      <td className="px-2.5 py-2 font-mono">
                        {JSON.stringify(fc.before)}
                      </td>
                      <td className="px-2.5 py-2 font-mono">
                        {JSON.stringify(fc.after)}
                      </td>
                    </tr>
                  )),
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
