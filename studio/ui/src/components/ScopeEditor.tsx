import { useEffect, useId, useRef, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import type { Scope } from "../types/api";

interface ScopeEditorProps {
  label?: string;
  scope: Scope;
  onChange: (next: Scope) => void;
  defaultKey?: string;
  defaultValue?: string;
}

interface Row {
  id: number;
  key: string;
  value: string;
}

export function formatScope(scope?: Scope): string {
  if (!scope) return "";
  return Object.keys(scope)
    .sort()
    .filter((k) => scope[k] !== undefined && scope[k] !== "")
    .map((k) => `${k}=${scope[k]}`)
    .join(", ");
}

function toRows(scope: Scope, nextID: () => number): Row[] {
  return Object.keys(scope)
    .sort()
    .map((k) => ({ id: nextID(), key: k, value: scope[k] ?? "" }));
}

function toScope(rows: Row[]): Scope {
  const out: Scope = {};
  for (const r of rows) {
    const k = r.key.trim();
    const v = r.value.trim();
    if (k && v) {
      out[k] = v;
    }
  }
  return out;
}

export function ScopeEditor({
  label = "Scope Labels (key = value)",
  scope,
  onChange,
  defaultKey = "region",
  defaultValue = "",
}: ScopeEditorProps) {
  const idPrefix = useId();
  const idCounter = useRef(1);
  const nextID = () => idCounter.current++;
  const [rows, setRows] = useState<Row[]>(() => toRows(scope, nextID));
  const serialized = formatScope(scope);

  useEffect(() => {
    if (formatScope(toScope(rows)) !== serialized) {
      setRows(toRows(scope, nextID));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serialized]);

  function commitRows(updated: Row[]) {
    setRows(updated);
    onChange(toScope(updated));
  }

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-semibold text-slate-600">{label}</span>
        <button
          type="button"
          onClick={() =>
            commitRows([
              ...rows,
              { id: nextID(), key: rows.length === 0 ? defaultKey : "", value: rows.length === 0 ? defaultValue : "" },
            ])
          }
          className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-0.5 text-[11px] font-medium text-slate-700 hover:bg-slate-50"
        >
          <Plus className="h-3 w-3" /> Add Label
        </button>
      </div>

      {rows.length === 0 ? (
        <div className="rounded-lg border border-dashed border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-500">
          No scope labels set (base resolution)
        </div>
      ) : (
        <div className="flex flex-col gap-1.5">
          {rows.map((row) => (
            <div
              key={row.id}
              className="grid grid-cols-[1fr_1fr_auto] items-center gap-1.5"
            >
              <input
                id={`${idPrefix}-key-${row.id}`}
                name="scopeKey"
                type="text"
                value={row.key}
                placeholder="key (e.g. tenant, region, plan)"
                onChange={(e) => {
                  const next = rows.map((r) =>
                    r.id === row.id ? { ...r, key: e.target.value } : r,
                  );
                  commitRows(next);
                }}
                className="rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-mono"
              />
              <input
                id={`${idPrefix}-value-${row.id}`}
                name="scopeValue"
                type="text"
                value={row.value}
                placeholder="value (e.g. acme, eu, pro)"
                onChange={(e) => {
                  const next = rows.map((r) =>
                    r.id === row.id ? { ...r, value: e.target.value } : r,
                  );
                  commitRows(next);
                }}
                className="rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-mono"
              />
              <button
                type="button"
                onClick={() =>
                  commitRows(rows.filter((r) => r.id !== row.id))
                }
                className="rounded-md border border-slate-200 bg-white p-1.5 text-slate-500 hover:text-red-600"
                title="Remove label"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
