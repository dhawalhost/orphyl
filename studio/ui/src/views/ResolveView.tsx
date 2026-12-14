import { useEffect, useState } from "react";
import { Layers, PackageCheck, Play } from "lucide-react";
import { DagGraph } from "@/components/DagGraph";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { ScopeEditor, formatScope } from "@/components/ScopeEditor";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { apiRequest, downloadJsonFile } from "@/lib/api";
import type {
  Bundle,
  GraphResponse,
  ImpactReport,
  MaterializedGraph,
  Reference,
  ResolveResponse,
  Scope,
  WorkspaceResponse,
} from "@/types/api";

function formatRef(r: Reference): string {
  return r.version ? `${r.kind}/${r.id}@${r.version}` : `${r.kind}/${r.id}`;
}

interface ResolveViewProps {
  workspace: WorkspaceResponse;
}

export function ResolveView({ workspace }: ResolveViewProps) {
  const defaultRoot =
    workspace.definitions[workspace.definitions.length - 1]?.ref ?? "";
  const [root, setRoot] = useState(defaultRoot);
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [graph, setGraph] = useState<GraphResponse | null>(null);
  const [resolveRes, setResolveRes] = useState<ResolveResponse | null>(null);
  const [materialized, setMaterialized] = useState<MaterializedGraph | null>(null);
  const [showMaterialized, setShowMaterialized] = useState(false);
  const [impact, setImpact] = useState<ImpactReport | null>(null);
  const [selectedNode, setSelectedNode] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [freezing, setFreezing] = useState(false);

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
            scope,
            overlayKeys: selectedOverlays,
          }),
        }),
      ]);
      setGraph(gData);
      setResolveRes(rData);
      if (showMaterialized) {
        const mData = await apiRequest<MaterializedGraph>("/api/v1/materialize", {
          method: "POST",
          body: JSON.stringify({
            root: targetRoot,
            scope,
            overlayKeys: selectedOverlays,
          }),
        });
        setMaterialized(mData);
      }
      const keys = Object.keys(rData.resolved.definitions ?? {}).sort();
      setSelectedNode((prev) => (prev && keys.includes(prev) ? prev : targetRoot));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  async function toggleMaterialized() {
    const next = !showMaterialized;
    setShowMaterialized(next);
    if (next && root) {
      setError("");
      try {
        const mData = await apiRequest<MaterializedGraph>("/api/v1/materialize", {
          method: "POST",
          body: JSON.stringify({
            root,
            scope,
            overlayKeys: selectedOverlays,
          }),
        });
        setMaterialized(mData);
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      }
    }
  }

  async function handleFreezeBundle() {
    if (!root) return;
    setError("");
    setFreezing(true);
    try {
      const bundle = await apiRequest<Bundle>("/api/v1/bundle", {
        method: "POST",
        body: JSON.stringify({ root }),
      });
      const safeName = root.replace(/[/@]/g, "_");
      downloadJsonFile(`${safeName}_bundle.json`, JSON.stringify(bundle, null, 2));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setFreezing(false);
    }
  }

  useEffect(() => {
    if (!selectedNode) {
      setImpact(null);
      return;
    }
    let cancelled = false;
    void apiRequest<ImpactReport>(
      `/api/v1/impact?target=${encodeURIComponent(selectedNode)}`,
    )
      .then((res) => {
        if (!cancelled) setImpact(res);
      })
      .catch(() => {
        if (!cancelled) setImpact(null);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedNode]);

  useEffect(() => {
    if (root) {
      void runResolve(root);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [root]);

  function toggleOverlay(key: string, ovScope?: Scope) {
    setSelectedOverlays((prev) => {
      const exists = prev.includes(key);
      if (!exists) {
        if (ovScope) {
          setScope((cur) => {
            const next = { ...cur };
            for (const [k, v] of Object.entries(ovScope)) {
              if (!next[k] && v) next[k] = v;
            }
            return next;
          });
        }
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
    <div className="space-y-6">
      <PageHeader
        eyebrow="Workspace · Definition Graph"
        headingAs="h1"
        title="Graph, Resolution & Provenance"
        description="Inspect exact-version DAG edges, compose ordered stacked overlays, and audit RFC 6901 leaf provenance."
      />

      <ErrorBanner kind="error" message={error} />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-5 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
          <div className="space-y-1.5">
            <Label htmlFor="resolve-root">Root Definition</Label>
            <NativeSelect
              id="resolve-root"
              name="resolveRoot"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
              className="font-mono"
            >
              {workspace.definitions.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref} (kindVersion {d.kindVersion})
                </option>
              ))}
            </NativeSelect>
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="tenant" />

          <div className="flex flex-wrap gap-2 lg:mt-5">
            <Button
              type="button"
              onClick={() => void runResolve()}
              disabled={loading}
            >
              <Play className="h-3.5 w-3.5" />
              {loading ? "Resolving..." : "Resolve Graph"}
            </Button>
            <Button
              type="button"
              variant={showMaterialized ? "secondary" : "outline"}
              onClick={() => void toggleMaterialized()}
              disabled={!root}
            >
              <Layers className="h-3.5 w-3.5" />
              {showMaterialized ? "Hide Materialized" : "Materialize Tree"}
            </Button>
            <Button
              type="button"
              variant="outline"
              onClick={() => void handleFreezeBundle()}
              disabled={!root || freezing}
            >
              <PackageCheck className="h-3.5 w-3.5" />
              {freezing ? "Freezing..." : "Freeze Bundle"}
            </Button>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="items-center">
          <div>
            <CardTitle>Explicit Overlays in Workspace</CardTitle>
            <CardDescription>Click order defines stack precedence (later overrides earlier per path)</CardDescription>
          </div>
          <Badge variant="mono">{selectedOverlays.length} selected</Badge>
        </CardHeader>
        <CardContent>
          {workspace.overlays.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              No overlays loaded. Use Overlay Builder to author one.
            </p>
          ) : (
            <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2 lg:grid-cols-3">
              {workspace.overlays.map((o, idx) => {
                const targetStr = formatRef(o.target);
                const scopeSummary = formatScope(o.scope);
                const orderIdx = selectedOverlays.indexOf(o.key);
                return (
                  <label
                    key={o.key}
                    className="flex cursor-pointer items-start gap-2.5 rounded-lg border border-border bg-surface-subtle p-3 transition-colors hover:bg-surface-hover"
                  >
                    <input
                      id={`resolve-overlay-${idx}`}
                      name="resolveOverlayKeys"
                      type="checkbox"
                      checked={orderIdx >= 0}
                      onChange={() => toggleOverlay(o.key, o.scope)}
                      className="mt-0.5 h-4 w-4 accent-primary"
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-mono text-xs font-semibold text-foreground">
                          {o.key}
                        </span>
                        {orderIdx >= 0 && (
                          <Badge variant="brand" className="shrink-0 font-mono text-[10px]">
                            #{orderIdx + 1}
                          </Badge>
                        )}
                      </div>
                      <div className="truncate text-xs text-muted-foreground">
                        target: <span className="font-mono">{targetStr}</span>
                        {scopeSummary ? ` | ${scopeSummary}` : ""}
                      </div>
                    </div>
                  </label>
                );
              })}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="items-center">
          <CardTitle>Dependency Graph (DAG)</CardTitle>
          {graph && (
            <Badge variant="mono">
              {Object.keys(graph.edges).length} nodes • deps: {graph.dependencies.length}
            </Badge>
          )}
        </CardHeader>
        <CardContent>
          <DagGraph
            graph={graph}
            resolved={resolveRes?.resolved ?? null}
            selectedNode={selectedNode}
            onSelectNode={setSelectedNode}
          />
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <Card>
          <CardHeader className="items-center">
            <CardTitle>Inspecting Node</CardTitle>
            <NativeSelect
              id="resolve-inspect-node"
              name="inspectNode"
              value={selectedNode}
              onChange={(e) => setSelectedNode(e.target.value)}
              containerClassName="w-auto min-w-[220px]"
              className="h-8 font-mono"
            >
              {nodeKeys.map((k) => (
                <option key={k} value={k}>
                  {k}
                </option>
              ))}
            </NativeSelect>
          </CardHeader>
          <CardContent>
            {activeNode ? (
              <JsonCodeBox
                title="Effective Definition Spec"
                value={activeNode.definition.spec}
                downloadName={`${activeNode.definition.metadata.id}${activeNode.definition.metadata.version ? `_v${activeNode.definition.metadata.version}` : ""}_resolved.json`}
              />
            ) : (
              <div className="text-xs text-muted-foreground">No node selected.</div>
            )}
          </CardContent>
        </Card>

        <Card className="overflow-hidden">
          <CardHeader>
            <CardTitle>Leaf Provenance (RFC 6901)</CardTitle>
            <Badge variant="mono">{provKeys.length} path(s)</Badge>
          </CardHeader>
          <div className="max-h-[420px] overflow-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Pointer</TableHead>
                  <TableHead>Source</TableHead>
                  <TableHead>Attribution</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {provKeys.map((ptr) => {
                  const p = activeNode!.provenance[ptr];
                  const isOv = p.source === "overlay";
                  const scopeStr = formatScope(p.scope);
                  const attr = isOv
                    ? `${p.overlay ?? ""}${scopeStr ? ` (${scopeStr})` : ""}`
                    : p.definition ?? "";
                  return (
                    <TableRow key={ptr}>
                      <TableCell className="font-mono">{ptr}</TableCell>
                      <TableCell>
                        <Badge variant={isOv ? "brand" : "default"}>{p.source}</Badge>
                      </TableCell>
                      <TableCell className="font-mono text-muted-foreground">{attr}</TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        </Card>
      </div>

      {showMaterialized && materialized && (
        <Card>
          <CardHeader className="items-center">
            <div>
              <CardTitle>Materialized Spec Tree</CardTitle>
              <CardDescription>
                Recursively expanded references with remapped RFC 6901 provenance
              </CardDescription>
            </div>
            <Badge variant="mono">
              {Object.keys(materialized.provenance ?? {}).length} leaf path(s)
            </Badge>
          </CardHeader>
          <CardContent>
            <JsonCodeBox
              title="Materialized JSON"
              value={materialized.spec}
              downloadName={`${root.replace(/[/@]/g, "_")}_materialized.json`}
            />
          </CardContent>
        </Card>
      )}

      {selectedNode && impact && (
        <Card className="overflow-hidden">
          <CardHeader className="items-center">
            <div>
              <CardTitle>Impact / Used By</CardTitle>
              <CardDescription>
                Definitions in the workspace referencing{" "}
                <span className="font-mono">{selectedNode}</span>
              </CardDescription>
            </div>
            <Badge variant="mono">
              {(impact.direct ?? []).length} direct • {(impact.transitive ?? []).length} transitive
            </Badge>
          </CardHeader>
          {(impact.direct ?? []).length === 0 ? (
            <CardContent>
              <p className="text-xs text-muted-foreground">
                No other definitions in this workspace reference {selectedNode}.
              </p>
            </CardContent>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Dependent</TableHead>
                  <TableHead>Reference Path</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(impact.direct ?? []).map((edge) => {
                  const depStr = formatRef(edge.dependent);
                  return (
                    <TableRow key={`${depStr}:${edge.path}`}>
                      <TableCell className="font-mono">{depStr}</TableCell>
                      <TableCell className="font-mono text-muted-foreground">
                        {edge.path}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
        </Card>
      )}

      <Card className="overflow-hidden">
        <CardHeader className="items-center">
          <CardTitle>Graph Diff vs. Base</CardTitle>
          <Badge variant={diff?.changed ? "brand" : "default"}>
            {diff?.changed ? `${diff.nodes.length} Node(s) Modified` : "Unchanged vs Base"}
          </Badge>
        </CardHeader>
        {!diff?.changed ? (
          <CardContent>
            <p className="text-xs text-muted-foreground">
              Effective graph matches base snapshots (no overlay differences).
            </p>
          </CardContent>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Node</TableHead>
                <TableHead>Pointer</TableHead>
                <TableHead>Op</TableHead>
                <TableHead>Before</TableHead>
                <TableHead>After</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {diff.nodes.flatMap((n) =>
                (n.fieldChanges ?? []).map((fc) => (
                  <TableRow key={`${n.key}:${fc.path}`}>
                    <TableCell className="font-mono">{n.key}</TableCell>
                    <TableCell className="font-mono">{fc.path}</TableCell>
                    <TableCell>
                      <Badge variant="brand">{fc.op}</Badge>
                    </TableCell>
                    <TableCell className="font-mono text-muted-foreground">
                      {JSON.stringify(fc.before)}
                    </TableCell>
                    <TableCell className="font-mono">{JSON.stringify(fc.after)}</TableCell>
                  </TableRow>
                )),
              )}
            </TableBody>
          </Table>
        )}
      </Card>
    </div>
  );
}
