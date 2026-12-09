import type { Provenance } from "../types/api";
import { formatScope } from "./ScopeEditor";

interface ProvenanceListProps {
  title?: string;
  provenance?: Record<string, Provenance>;
  compact?: boolean;
}

export function ProvenanceList({
  title = "Parameter Provenance",
  provenance,
  compact = false,
}: ProvenanceListProps) {
  const entries = Object.entries(provenance ?? {}).sort(([a], [b]) =>
    a.localeCompare(b),
  );
  if (entries.length === 0) {
    return null;
  }

  return (
    <div>
      <h3
        className={`font-semibold uppercase tracking-wide text-slate-500 ${
          compact ? "mb-1.5 text-[11px]" : "mb-2 text-xs"
        }`}
      >
        {title}
      </h3>
      <div className="flex flex-col gap-1.5">
        {entries.map(([path, p]) => {
          const isOv = p.source === "overlay";
          const scopeStr = formatScope(p.scope);
          return (
            <div
              key={path}
              className={`flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50 text-xs ${
                compact ? "px-2.5 py-1" : "px-3 py-1.5"
              }`}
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
                  ? `${p.overlay ?? "overlay"}${scopeStr ? ` (${scopeStr})` : ""}`
                  : `base: ${p.definition ?? "definition"}`}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}
