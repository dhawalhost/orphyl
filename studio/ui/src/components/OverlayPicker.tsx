import { useId } from "react";
import type { OverlayItem, Scope } from "@/types/api";
import { formatScope } from "./ScopeEditor";

interface OverlayPickerProps {
  overlays: OverlayItem[];
  selectedOverlays: string[];
  onToggle: (key: string, ovScope?: Scope) => void;
}

export function OverlayPicker({
  overlays,
  selectedOverlays,
  onToggle,
}: OverlayPickerProps) {
  const idPrefix = useId();
  return (
    <div>
      <div className="mb-2 text-xs font-semibold text-muted-foreground">
        Explicit Overlays in Workspace
      </div>
      {overlays.length === 0 ? (
        <p className="text-xs text-muted-foreground">No overlays loaded in workspace.</p>
      ) : (
        <div className="flex flex-col gap-1.5">
          {overlays.map((o, idx) => (
            <label
              key={o.key}
              className="flex cursor-pointer items-center gap-2.5 rounded-lg border border-border bg-surface-subtle p-2.5 text-xs transition-colors hover:bg-surface-hover"
            >
              <input
                id={`${idPrefix}-overlay-${idx}`}
                name="overlayKeys"
                type="checkbox"
                checked={selectedOverlays.includes(o.key)}
                onChange={() => onToggle(o.key, o.scope)}
                className="h-4 w-4 accent-primary"
              />
              <code className="font-semibold text-foreground">{o.key}</code>
              <span className="text-muted-foreground">
                → {o.target.kind}/{o.target.id}@{o.target.version}
                {formatScope(o.scope) ? ` | ${formatScope(o.scope)}` : ""}
              </span>
            </label>
          ))}
        </div>
      )}
    </div>
  );
}
