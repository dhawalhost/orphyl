import { useId } from "react";
import type { OverlayItem, Scope } from "../types/api";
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
      <div className="mb-2 text-xs font-semibold text-slate-600">
        Explicit Overlays in Workspace
      </div>
      {overlays.length === 0 ? (
        <p className="text-xs text-slate-500">No overlays loaded in workspace.</p>
      ) : (
        <div className="flex flex-col gap-1.5">
          {overlays.map((o, idx) => (
            <label
              key={o.key}
              className="flex cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 p-2 text-xs"
            >
              <input
                id={`${idPrefix}-overlay-${idx}`}
                name="overlayKeys"
                type="checkbox"
                checked={selectedOverlays.includes(o.key)}
                onChange={() => onToggle(o.key, o.scope)}
                className="h-4 w-4 accent-blue-700"
              />
              <code className="font-semibold text-slate-800">{o.key}</code>
              <span className="text-slate-500">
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
