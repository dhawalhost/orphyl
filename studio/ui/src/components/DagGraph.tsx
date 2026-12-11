import type { GraphResponse, ResolvedGraph } from "../types/api";

interface DagGraphProps {
  graph: GraphResponse | null;
  resolved: ResolvedGraph | null;
  selectedNode: string;
  onSelectNode: (nodeKey: string) => void;
}

export function DagGraph({
  graph,
  resolved,
  selectedNode,
  onSelectNode,
}: DagGraphProps) {
  const nodes = Object.keys(graph?.edges ?? {}).sort();
  if (!graph || nodes.length === 0) {
    return (
      <div className="py-6 text-center text-xs text-muted-foreground">
        Select a root Definition to render its dependency DAG.
      </div>
    );
  }

  const depth: Record<string, number> = {};
  for (const n of nodes) depth[n] = 0;
  for (let pass = 0; pass < nodes.length; pass++) {
    for (const u of nodes) {
      for (const v of graph.edges[u] ?? []) {
        if ((depth[v] ?? 0) < (depth[u] ?? 0) + 1) {
          depth[v] = (depth[u] ?? 0) + 1;
        }
      }
    }
  }

  const layers: Record<number, string[]> = {};
  let maxDepth = 0;
  for (const n of nodes) {
    const d = depth[n] ?? 0;
    if (d > maxDepth) maxDepth = d;
    layers[d] = layers[d] ?? [];
    layers[d].push(n);
  }

  const nodeW = 248;
  const nodeH = 54;
  const xGap = 76;
  const yGap = 22;
  const maxRows = Math.max(1, ...Object.values(layers).map((l) => l.length));
  const width = Math.max(580, (maxDepth + 1) * (nodeW + xGap) + 40);
  const height = Math.max(130, maxRows * (nodeH + yGap) + 40);

  const pos: Record<string, { x: number; y: number }> = {};
  for (const [dStr, list] of Object.entries(layers)) {
    const d = Number(dStr);
    list.forEach((n, idx) => {
      pos[n] = { x: 20 + d * (nodeW + xGap), y: 20 + idx * (nodeH + yGap) };
    });
  }

  const overlaidSet = new Set<string>();
  for (const [k, rd] of Object.entries(resolved?.definitions ?? {})) {
    if (Object.values(rd.provenance ?? {}).some((p) => p.source === "overlay")) {
      overlaidSet.add(k);
    }
  }

  return (
    <div className="overflow-x-auto py-1">
      <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="select-none">
        <defs>
          <marker id="dag-arrow" markerWidth="8" markerHeight="8" refX="7" refY="3" orient="auto">
            <path d="M0,0 L0,6 L7,3 z" fill="var(--dag-arrow)" />
          </marker>
        </defs>
        {nodes.flatMap((u) =>
          (graph.edges[u] ?? []).map((v) => {
            const p1 = pos[u];
            const p2 = pos[v];
            if (!p1 || !p2) return null;
            const x1 = p1.x + nodeW;
            const y1 = p1.y + nodeH / 2;
            const x2 = p2.x;
            const y2 = p2.y + nodeH / 2;
            const cx = (x1 + x2) / 2;
            return (
              <path
                key={`${u}->${v}`}
                d={`M ${x1} ${y1} C ${cx} ${y1}, ${cx} ${y2}, ${x2} ${y2}`}
                fill="none"
                stroke="var(--dag-edge)"
                strokeWidth="1.5"
                markerEnd="url(#dag-arrow)"
              />
            );
          }),
        )}
        {nodes.map((n) => {
          const p = pos[n];
          const isOverlaid = overlaidSet.has(n);
          const isSelected = n === selectedNode;
          const shortLabel = n.length > 33 ? n.slice(0, 31) + ".." : n;
          const kv = graph.kindVersions?.[n] ?? "";
          return (
            <g
              key={n}
              transform={`translate(${p.x},${p.y})`}
              onClick={() => onSelectNode(n)}
              className="cursor-pointer"
            >
              <rect
                width={nodeW}
                height={nodeH}
                rx={9}
                fill={isOverlaid ? "var(--dag-overlaid-fill)" : "var(--card)"}
                stroke={isSelected || isOverlaid ? "var(--primary)" : "var(--border)"}
                strokeWidth={isSelected ? 2.5 : 1.5}
              />
              <text x={12} y={22} fill="var(--foreground)" className="font-mono text-[11.5px] font-semibold">
                {shortLabel}
              </text>
              <text x={12} y={40} fill="var(--muted-foreground)" className="font-mono text-[10.5px]">
                {`kindVersion: ${kv}${isOverlaid ? " • overlaid" : ""}`}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}
