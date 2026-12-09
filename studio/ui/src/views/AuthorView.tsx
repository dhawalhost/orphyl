import { useEffect, useState } from "react";
import { RotateCcw, Save, ShieldCheck } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { SchemaFormField } from "../components/SchemaFormField";
import {
  apiRequest,
  collectValuesWildcard,
  defaultForSchema,
  deleteAtTokens,
  parsePointer,
  setAtTokens,
} from "../lib/api";
import type {
  DefinitionAuthorResponse,
  Kind,
  WorkspaceResponse,
} from "../types/api";

interface AuthorViewProps {
  workspace: WorkspaceResponse;
  onWorkspaceChanged: () => Promise<void>;
}

export function AuthorView({ workspace, onWorkspaceChanged }: AuthorViewProps) {
  const firstKindKey = workspace.kinds[0]
    ? `${workspace.kinds[0].metadata.id}@${workspace.kinds[0].metadata.version}`
    : "";

  const [kindKey, setKindKey] = useState(firstKindKey);
  const [defID, setDefID] = useState("custom_def");
  const [version, setVersion] = useState("1.0.0");
  const [spec, setSpec] = useState<Record<string, unknown>>({});
  const [rawMode, setRawMode] = useState(false);
  const [rawText, setRawText] = useState("{}");
  const [banner, setBanner] = useState<{ kind: "error" | "success"; message: string } | null>(null);

  const selectedKind: Kind | undefined = workspace.kinds.find(
    (k) => `${k.metadata.id}@${k.metadata.version}` === kindKey,
  );

  function resetSpecToKind(k: Kind | undefined) {
    if (!k) return;
    const initial = defaultForSchema(
      k,
      k.spec.schema,
      "",
      workspace.definitions,
    ) as Record<string, unknown>;
    setSpec(initial);
    setRawText(JSON.stringify(initial, null, 2));
    setBanner(null);
  }

  useEffect(() => {
    if (!selectedKind && workspace.kinds.length > 0) {
      const k = workspace.kinds[0];
      setKindKey(`${k.metadata.id}@${k.metadata.version}`);
      resetSpecToKind(k);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workspace.kinds]);

  useEffect(() => {
    if (selectedKind) {
      resetSpecToKind(selectedKind);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kindKey]);

  function handleFieldChange(tokens: string[], nextVal: unknown, remove?: boolean) {
    setSpec((prev) => {
      const updated = remove
        ? deleteAtTokens(prev, tokens)
        : setAtTokens(prev, tokens, nextVal);
      setRawText(JSON.stringify(updated, null, 2));
      return updated;
    });
  }

  const envelope = {
    apiVersion: "config/v1",
    kind: selectedKind?.metadata.id ?? "",
    metadata: {
      id: defID.trim(),
      version: version.trim(),
      kindVersion: selectedKind?.metadata.version ?? "",
    },
    spec,
  };

  async function submit(dryRun: boolean) {
    setBanner(null);
    try {
      const res = await apiRequest<DefinitionAuthorResponse>(
        "/api/v1/definitions",
        {
          method: "POST",
          body: JSON.stringify({ definition: envelope, dryRun }),
        },
      );
      setBanner({
        kind: "success",
        message: dryRun
          ? `VALID DRY-RUN: ${res.ref} (sha256: ${res.contentHash})`
          : `SAVED SNAPSHOT: ${res.ref}${res.writtenFile ? ` -> ${res.writtenFile}` : " (in-memory)"}`,
      });
      if (!dryRun) {
        await onWorkspaceChanged();
      }
    } catch (err) {
      setBanner({
        kind: "error",
        message: err instanceof Error ? err.message : String(err),
      });
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Schema-Driven Definition Author
        </h1>
        <p className="text-sm text-slate-500">
          Generate canonical Definition JSON from Kind schemas, typed reference
          pickers, and live P2 constraint indicators.
        </p>
      </div>

      <div className="grid grid-cols-1 gap-3 rounded-xl border border-slate-200 bg-white p-4 sm:grid-cols-4 sm:items-end">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Kind @ Version
          </span>
          <select
            id="author-kind"
            name="authorKind"
            value={kindKey}
            onChange={(e) => setKindKey(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          >
            {workspace.kinds.map((k) => {
              const key = `${k.metadata.id}@${k.metadata.version}`;
              return (
                <option key={key} value={key}>
                  {key}
                </option>
              );
            })}
          </select>
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Definition ID
          </span>
          <input
            id="author-id"
            name="authorId"
            type="text"
            value={defID}
            onChange={(e) => setDefID(e.target.value)}
            placeholder="no whitespace, / or @"
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Snapshot Version
          </span>
          <input
            id="author-version"
            name="authorVersion"
            type="text"
            value={version}
            onChange={(e) => setVersion(e.target.value)}
            placeholder="e.g. 1.0.0"
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          />
        </label>

        <label className="flex items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs font-medium text-slate-700 cursor-pointer">
          <input
            id="author-raw-mode"
            name="authorRawMode"
            type="checkbox"
            checked={rawMode}
            onChange={(e) => {
              const next = e.target.checked;
              setRawMode(next);
              if (next) {
                setRawText(JSON.stringify(spec, null, 2));
              } else {
                try {
                  setSpec(JSON.parse(rawText) as Record<string, unknown>);
                  setBanner(null);
                } catch (err) {
                  setBanner({
                    kind: "error",
                    message: `Invalid raw JSON: ${err instanceof Error ? err.message : String(err)}`,
                  });
                }
              }
            }}
            className="h-4 w-4 accent-blue-700"
          />
          Raw JSON spec mode
        </label>
      </div>

      {selectedKind?.spec.constraints && selectedKind.spec.constraints.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {selectedKind.spec.constraints.map((c, idx) => {
            if (c.type === "sum-equals") {
              const nums = collectValuesWildcard(spec, parsePointer(c.path)).filter(
                (v): v is number => typeof v === "number" && !Number.isNaN(v),
              );
              const sum = nums.reduce((a, b) => a + b, 0);
              const ok = Math.abs(sum - Number(c.target)) < 1e-9;
              return (
                <span
                  key={idx}
                  className={`rounded-full px-3 py-1 text-xs font-semibold font-mono ${
                    ok
                      ? "bg-emerald-50 text-emerald-700"
                      : "bg-amber-50 text-amber-800"
                  }`}
                >
                  sum-equals {c.path}: {sum} / {String(c.target)}
                </span>
              );
            }
            if (c.type === "unique-by") {
              const vals = collectValuesWildcard(spec, parsePointer(c.path));
              const ok = new Set(vals.map((v) => JSON.stringify(v))).size === vals.length;
              return (
                <span
                  key={idx}
                  className={`rounded-full px-3 py-1 text-xs font-semibold font-mono ${
                    ok
                      ? "bg-emerald-50 text-emerald-700"
                      : "bg-amber-50 text-amber-800"
                  }`}
                >
                  unique-by {c.path}
                </span>
              );
            }
            return (
              <span
                key={idx}
                className="rounded-full bg-slate-100 px-3 py-1 text-xs font-semibold font-mono text-slate-700"
              >
                {c.type} {c.path} → {c.ref_path}
                {c.target_path}
              </span>
            );
          })}
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <div className="mb-3 flex items-center justify-between">
            <h2 className="text-sm font-semibold text-slate-900">Spec Fields</h2>
            <button
              type="button"
              onClick={() => resetSpecToKind(selectedKind)}
              className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <RotateCcw className="h-3.5 w-3.5" /> Reset Defaults
            </button>
          </div>
          {!selectedKind ? (
            <p className="text-xs text-slate-500">No Kinds registered.</p>
          ) : rawMode ? (
            <textarea
              id="author-spec-json"
              name="authorSpecJson"
              rows={18}
              value={rawText}
              onChange={(e) => {
                setRawText(e.target.value);
                try {
                  setSpec(JSON.parse(e.target.value) as Record<string, unknown>);
                } catch {
                  // Allow intermediate invalid JSON while typing
                }
              }}
              className="w-full rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs"
            />
          ) : (
            <SchemaFormField
              kind={selectedKind}
              schema={selectedKind.spec.schema}
              tokens={[]}
              value={spec}
              required={true}
              definitions={workspace.definitions}
              onChange={handleFieldChange}
            />
          )}
        </div>

        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <JsonCodeBox
            title="Canonical Definition Envelope"
            value={envelope}
            downloadName={`${defID || "definition"}_v${version || "1.0.0"}.json`}
          />
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={() => void submit(true)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-50"
            >
              <ShieldCheck className="h-4 w-4" /> Dry-Run Validate
            </button>
            <button
              type="button"
              onClick={() => void submit(false)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-700 px-3.5 py-2 text-xs font-semibold text-white hover:bg-blue-800"
            >
              <Save className="h-4 w-4" /> Save Immutable Snapshot
            </button>
          </div>
          {banner && <ErrorBanner kind={banner.kind} message={banner.message} />}
        </div>
      </div>
    </div>
  );
}
