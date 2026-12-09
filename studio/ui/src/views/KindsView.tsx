import { useState } from "react";
import { JsonCodeBox } from "../components/JsonCodeBox";
import type { WorkspaceResponse } from "../types/api";

interface KindsViewProps {
  workspace: WorkspaceResponse;
}

export function KindsView({ workspace }: KindsViewProps) {
  const [query, setQuery] = useState("");
  const filtered = workspace.kinds.filter((k) =>
    `${k.metadata.id}@${k.metadata.version}`
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  );

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold text-slate-900">
            Registered Kinds Catalog
          </h1>
          <p className="text-sm text-slate-500">
            Draft 2020-12 JSON Schemas, typed reference rules, override policies,
            and P2 semantic constraints.
          </p>
        </div>
        <input
          id="kinds-search"
          name="kindsSearch"
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Filter kinds (e.g. traffic_policy)"
          className="w-64 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-sm"
        />
      </div>

      <div className="flex flex-col gap-4">
        {filtered.map((k) => {
          const refStr = `${k.metadata.id}@${k.metadata.version}`;
          return (
            <div
              key={refStr}
              className="rounded-xl border border-slate-200 bg-white p-4"
            >
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <h2 className="font-mono text-base font-bold text-slate-900">
                  {refStr}
                </h2>
                <div className="flex flex-wrap gap-1.5 text-xs">
                  <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-medium text-slate-700">
                    refs: {k.spec.references?.length ?? 0}
                  </span>
                  <span className="rounded-full bg-blue-50 px-2.5 py-0.5 font-medium text-blue-700">
                    overrides: {k.spec.overrides?.length ?? 0}
                  </span>
                  <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 font-medium text-emerald-700">
                    constraints: {k.spec.constraints?.length ?? 0}
                  </span>
                </div>
              </div>
              <JsonCodeBox title="Kind Spec" value={k.spec} maxHeightClass="max-h-80" />
            </div>
          );
        })}
      </div>
    </div>
  );
}
