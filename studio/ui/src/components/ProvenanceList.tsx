import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import type { Provenance } from "@/types/api";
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
        className={cn(
          "font-semibold uppercase tracking-wide text-muted-foreground",
          compact ? "mb-1.5 text-[11px]" : "mb-2 text-xs",
        )}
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
              className={cn(
                "flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-subtle text-xs",
                compact ? "px-2.5 py-1.5" : "px-3 py-2",
              )}
            >
              <code className="text-foreground">{path}</code>
              <Badge variant={isOv ? "brand" : "mono"} className="font-mono">
                {isOv
                  ? `${p.overlay ?? "overlay"}${scopeStr ? ` (${scopeStr})` : ""}`
                  : `base: ${p.definition ?? "definition"}`}
              </Badge>
            </div>
          );
        })}
      </div>
    </div>
  );
}
