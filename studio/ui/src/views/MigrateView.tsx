import { useEffect, useState } from "react";
import { ArrowRight, CheckCircle2, ShieldAlert } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { apiRequest, formatEngineError } from "../lib/api";
import type { MigrationRunResponse, WorkspaceResponse } from "../types/api";

interface MigrateViewProps {
  workspace: WorkspaceResponse;
  onWorkspaceChanged: () => Promise<void>;
}

export function MigrateView({ workspace, onWorkspaceChanged }: MigrateViewProps) {
  const [migKey, setMigKey] = useState(workspace.migrations[0]?.artifact ?? "");
  const [targetRef, setTargetRef] = useState(workspace.definitions[0]?.ref ?? "");
  const [newVersion, setNewVersion] = useState("2.0.0");
  const [newOverlayVersion, setNewOverlayVersion] = useState("");
  const [checkedOverlays, setCheckedOverlays] = useState<string[]>([]);
  const [result, setResult] = useState<MigrationRunResponse | null>(null);
  const [banner, setBanner] = useState<{ kind: "error" | "success"; message: string } | null>(null);

  const selectedMig = workspace.migrations.find((m) => m.artifact === migKey);

  useEffect(() => {
    if (!migKey && workspace.migrations.length > 0) {
      setMigKey(workspace.migrations[0].artifact);
    }
  }, [workspace.migrations, migKey]);

  useEffect(() => {
    if (selectedMig) {
      const match = workspace.definitions.find(
        (d) =>
          d.kind === selectedMig.targetKind &&
          d.kindVersion === selectedMig.fromKindVersion,
      );
      if (match) setTargetRef(match.ref);
      setNewVersion(selectedMig.toKindVersion);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [migKey]);

  const matchingOverlays = workspace.overlays.filter(
    (o) => `${o.target.kind}/${o.target.id}@${o.target.version}` === targetRef,
  );

  useEffect(() => {
    setCheckedOverlays(matchingOverlays.map((o) => o.key));
    setResult(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targetRef, workspace.overlays.length]);

  async function runMigration(apply: boolean) {
    setBanner(null);
    try {
      const res = await apiRequest<MigrationRunResponse>("/api/v1/migrations/run", {
        method: "POST",
        body: JSON.stringify({
          migrationKey: migKey,
          target: targetRef,
          newVersion: newVersion.trim(),
          newOverlayVersion: newOverlayVersion.trim() || undefined,
          overlayKeys: checkedOverlays,
          apply,
        }),
      });
      setResult(res);
      if (apply) {
        setBanner({
          kind: "success",
          message: `Applied migration: ${res.targetRef.kind}/${res.targetRef.id}@${res.targetRef.version}${
            res.writtenFiles?.length ? ` (${res.writtenFiles.length} file(s) written)` : ""
          }`,
        });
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
          Explicit Version Migrations
        </h1>
        <p className="text-sm text-slate-500">
          Upgrade Definitions declaratively across Kind versions, check overlay
          compatibility, and audit downstream pinned references.
        </p>
      </div>

      {banner && <ErrorBanner kind={banner.kind} message={banner.message} />}

      <div className="grid grid-cols-1 gap-3 rounded-xl border border-slate-200 bg-white p-4 sm:grid-cols-4">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Migration Artifact
          </span>
          <select
            id="migrate-migration"
            name="migrateMigration"
            value={migKey}
            onChange={(e) => setMigKey(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          >
            {workspace.migrations.length === 0 ? (
              <option value="">(no migrations in pack)</option>
            ) : (
              workspace.migrations.map((m) => (
                <option key={m.artifact} value={m.artifact}>
                  {m.artifact} ({m.fromKindVersion} → {m.toKindVersion})
                </option>
              ))
            )}
          </select>
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Source Definition
          </span>
          <select
            id="migrate-target"
            name="migrateTarget"
            value={targetRef}
            onChange={(e) => setTargetRef(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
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
            New Definition Version
          </span>
          <input
            id="migrate-new-version"
            name="migrateNewVersion"
            type="text"
            value={newVersion}
            onChange={(e) => setNewVersion(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            New Overlay Version (optional)
          </span>
          <input
            id="migrate-overlay-version"
            name="migrateOverlayVersion"
            type="text"
            value={newOverlayVersion}
            onChange={(e) => setNewOverlayVersion(e.target.value)}
            placeholder="defaults to new version"
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          />
        </label>
      </div>

      <div className="rounded-xl border border-slate-200 bg-white p-4">
        <h2 className="mb-2.5 text-sm font-semibold text-slate-900">
          Overlays Targeting {targetRef}
        </h2>
        {matchingOverlays.length === 0 ? (
          <p className="text-xs text-slate-500">
            No workspace overlays target this Definition.
          </p>
        ) : (
          <div className="grid grid-cols-1 gap-2 md:grid-cols-2 lg:grid-cols-3">
            {matchingOverlays.map((o, idx) => (
              <label
                key={o.key}
                className="flex cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 p-2.5"
              >
                <input
                  id={`migrate-overlay-${idx}`}
                  name="migrateOverlays"
                  type="checkbox"
                  checked={checkedOverlays.includes(o.key)}
                  onChange={(e) =>
                    setCheckedOverlays((prev) =>
                      e.target.checked
                        ? [...prev, o.key]
                        : prev.filter((k) => k !== o.key),
                    )
                  }
                  className="h-4 w-4 accent-blue-700"
                />
                <code className="text-xs text-slate-800">{o.key}</code>
              </label>
            ))}
          </div>
        )}

        <div className="mt-4 flex flex-wrap gap-2">
          <button
            type="button"
            disabled={!migKey}
            onClick={() => void runMigration(false)}
            className="rounded-lg border border-slate-200 bg-white px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          >
            Dry-Run Migration
          </button>
          <button
            type="button"
            disabled={!result?.compatible}
            onClick={() => void runMigration(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-800 disabled:opacity-45"
          >
            Apply Migration <ArrowRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      {result && (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div className="rounded-xl border border-slate-200 bg-white p-4">
              <JsonCodeBox
                title="Migrated Definition Snapshot"
                value={result.definition}
                downloadName={`${result.definition.metadata.id}_v${result.definition.metadata.version}.json`}
              />
            </div>

            <div className="rounded-xl border border-slate-200 bg-white p-4">
              <h2 className="mb-3 text-sm font-semibold text-slate-900">
                Field Changes
              </h2>
              <table className="w-full border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 bg-slate-50 text-[11px] uppercase text-slate-500">
                    <th className="px-2.5 py-2">Pointer</th>
                    <th className="px-2.5 py-2">Op</th>
                    <th className="px-2.5 py-2">Before</th>
                    <th className="px-2.5 py-2">After</th>
                  </tr>
                </thead>
                <tbody>
                  {result.fieldChanges.map((fc) => (
                    <tr key={fc.path} className="border-b border-slate-100">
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
                  ))}
                </tbody>
              </table>
            </div>
          </div>

          <div className="rounded-xl border border-slate-200 bg-white p-4">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-sm font-semibold text-slate-900">
                Overlay Retargeting &amp; Compatibility
              </h2>
              <span
                className={`inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-semibold ${
                  result.compatible
                    ? "bg-emerald-50 text-emerald-700"
                    : "bg-red-50 text-red-700"
                }`}
              >
                {result.compatible ? (
                  <CheckCircle2 className="h-3.5 w-3.5" />
                ) : (
                  <ShieldAlert className="h-3.5 w-3.5" />
                )}
                {result.compatible
                  ? "All Checked Overlays Compatible"
                  : "Blocked Overlay Detected"}
              </span>
            </div>
            {result.overlays.length === 0 ? (
              <p className="text-xs text-slate-500">No overlays checked.</p>
            ) : (
              <table className="w-full border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 bg-slate-50 text-[11px] uppercase text-slate-500">
                    <th className="px-2.5 py-2">Source Overlay</th>
                    <th className="px-2.5 py-2">Status</th>
                    <th className="px-2.5 py-2">Detail / Error</th>
                  </tr>
                </thead>
                <tbody>
                  {result.overlays.map((o) => (
                    <tr key={o.sourceOverlay} className="border-b border-slate-100">
                      <td className="px-2.5 py-2 font-mono">{o.sourceOverlay}</td>
                      <td className="px-2.5 py-2">
                        <span
                          className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                            o.compatible
                              ? "bg-emerald-50 text-emerald-700"
                              : "bg-red-50 text-red-700"
                          }`}
                        >
                          {o.compatible ? "PASS" : "BLOCKED"}
                        </span>
                      </td>
                      <td className="px-2.5 py-2 font-mono">
                        {o.compatible && o.migratedOverlay
                          ? `${o.migratedOverlay.metadata.id}@${o.migratedOverlay.metadata.version}`
                          : formatEngineError(o.error)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>

          <div className="rounded-xl border border-slate-200 bg-white p-4">
            <h2 className="mb-3 text-sm font-semibold text-slate-900">
              Downstream Dependents Still Pinning Source
            </h2>
            {result.dependents.length === 0 ? (
              <p className="text-xs text-slate-500">
                No downstream snapshots reference {targetRef}.
              </p>
            ) : (
              <table className="w-full border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 bg-slate-50 text-[11px] uppercase text-slate-500">
                    <th className="px-2.5 py-2">Dependent</th>
                    <th className="px-2.5 py-2">Path</th>
                    <th className="px-2.5 py-2">Current Pinned Ref</th>
                    <th className="px-2.5 py-2">Suggested New Ref</th>
                  </tr>
                </thead>
                <tbody>
                  {result.dependents.map((d, idx) => (
                    <tr key={idx} className="border-b border-slate-100 font-mono">
                      <td className="px-2.5 py-2">
                        {d.definition.kind}/{d.definition.id}@
                        {d.definition.version}
                      </td>
                      <td className="px-2.5 py-2">{d.path}</td>
                      <td className="px-2.5 py-2">{d.currentRef.version}</td>
                      <td className="px-2.5 py-2 text-blue-700">
                        {d.newRef.version}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
