import { useEffect, useState } from "react";
import { Lock, Plus, Save, ShieldCheck, Trash2 } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { ScopeEditor } from "../components/ScopeEditor";
import {
  apiRequest,
  cloneJSON,
  deleteAtTokens,
  findSubSchema,
  getAtTokens,
  parsePointer,
  setAtTokens,
} from "../lib/api";
import type {
  Kind,
  OverlayAuthorResponse,
  OverrideRule,
  Scope,
  WorkspaceResponse,
} from "../types/api";

interface OverlayViewProps {
  workspace: WorkspaceResponse;
  onWorkspaceChanged: () => Promise<void>;
}

export function OverlayView({ workspace, onWorkspaceChanged }: OverlayViewProps) {
  const [targetRef, setTargetRef] = useState(workspace.definitions[0]?.ref ?? "");
  const [ovID, setOvID] = useState("custom-overlay");
  const [ovVersion, setOvVersion] = useState("1.0.0");
  const [scope, setScope] = useState<Scope>({ tenant: "acme" });
  const [changes, setChanges] = useState<Record<string, unknown>>({});
  const [activeRules, setActiveRules] = useState<Record<string, boolean>>({});
  const [newKeyDraft, setNewKeyDraft] = useState<Record<string, { key: string; val: string }>>({});
  const [arrayDrafts, setArrayDrafts] = useState<Record<string, { text: string; error?: string }>>({});
  const [dryRunResult, setDryRunResult] = useState<OverlayAuthorResponse | null>(null);
  const [banner, setBanner] = useState<{ kind: "error" | "success"; message: string } | null>(null);

  const defItem = workspace.definitions.find((d) => d.ref === targetRef);
  const kind: Kind | undefined = defItem
    ? workspace.kinds.find(
        (k) =>
          k.metadata.id === defItem.kind &&
          k.metadata.version === defItem.kindVersion,
      )
    : undefined;

  useEffect(() => {
    if (!targetRef && workspace.definitions.length > 0) {
      setTargetRef(workspace.definitions[0].ref);
    }
  }, [workspace.definitions, targetRef]);

  useEffect(() => {
    setChanges({});
    setActiveRules({});
    setArrayDrafts({});
    setDryRunResult(null);
    setBanner(null);
  }, [targetRef]);

  function toggleRule(rule: OverrideRule, checked: boolean) {
    const tokens = parsePointer(rule.path);
    const baseVal = getAtTokens(defItem?.definition.spec ?? {}, tokens);
    const isArrayOp =
      rule.operation === "array-entry-upsert" ||
      rule.operation === "array-entry-replace";
    setActiveRules((prev) => ({ ...prev, [rule.path]: checked }));
    if (checked) {
      const seed =
        baseVal !== undefined
          ? cloneJSON(baseVal)
          : rule.operation === "replace-scalar"
            ? ""
            : isArrayOp
              ? []
              : {};
      setChanges((prev) => setAtTokens(prev, tokens, seed));
      if (isArrayOp) {
        setArrayDrafts((prev) => ({
          ...prev,
          [rule.path]: { text: JSON.stringify(seed, null, 2) },
        }));
      }
    } else {
      setChanges((prev) => deleteAtTokens(prev, tokens));
      if (isArrayOp) {
        setArrayDrafts((prev) => {
          const next = { ...prev };
          delete next[rule.path];
          return next;
        });
      }
    }
  }

  const overlayEnvelope = {
    apiVersion: "config/v1",
    kind: "Overlay",
    metadata: {
      id: ovID.trim(),
      version: ovVersion.trim(),
    },
    spec: {
      target: defItem
        ? { kind: defItem.kind, id: defItem.id, version: defItem.version }
        : { kind: "", id: "", version: "" },
      scope,
      changes,
    },
  };

  async function submitOverlay(dryRun: boolean) {
    setBanner(null);
    try {
      const res = await apiRequest<OverlayAuthorResponse>("/api/v1/overlays", {
        method: "POST",
        body: JSON.stringify({ overlay: overlayEnvelope, dryRun }),
      });
      setDryRunResult(res);
      setBanner({
        kind: "success",
        message: dryRun
          ? `VALID OVERLAY DRY-RUN: ${res.key} (${res.fieldChanges.length} field change(s))`
          : `SAVED OVERLAY: ${res.key}${res.writtenFile ? ` -> ${res.writtenFile}` : " (in-memory)"}`,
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

  const refPaths = (kind?.spec.references ?? []).map((r) => r.path);

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Bounded Scoped Overlay Builder
        </h1>
        <p className="text-sm text-slate-500">
          Exposes only extension points explicitly declared in{" "}
          <code className="font-mono text-xs">Kind.Spec.Overrides</code> with min/max
          guardrails and dry-run provenance.
        </p>
      </div>

      <div className="grid grid-cols-1 gap-4 rounded-xl border border-slate-200 bg-white p-4 lg:grid-cols-[1.5fr_1fr_0.7fr_1.4fr] lg:items-start">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Target Definition
          </span>
          <select
            id="overlay-target"
            name="overlayTarget"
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
            Overlay ID
          </span>
          <input
            id="overlay-id"
            name="overlayId"
            type="text"
            value={ovID}
            onChange={(e) => setOvID(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">Version</span>
          <input
            id="overlay-version"
            name="overlayVersion"
            type="text"
            value={ovVersion}
            onChange={(e) => setOvVersion(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-sm font-mono"
          />
        </label>

        <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" defaultValue="eu" />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="text-sm font-semibold text-slate-900">
            Allowed Override Extension Points
          </h2>

          {!(kind?.spec.overrides?.length) ? (
            <p className="text-xs text-slate-500">
              This Kind declares zero OverrideRules; overlays cannot customize it.
            </p>
          ) : (
            kind.spec.overrides.map((rule, ruleIdx) => {
              const safeRuleId = `${ruleIdx}_${rule.path.replace(/[^a-zA-Z0-9_-]/g, "_")}`;
              const tokens = parsePointer(rule.path);
              const baseVal = getAtTokens(defItem?.definition.spec ?? {}, tokens);
              const curVal = getAtTokens(changes, tokens);
              const scalarSchema = findSubSchema(kind.spec.schema, tokens);
              const enabled = Boolean(activeRules[rule.path]);

              const bounds: string[] = [];
              if (rule.min !== undefined) bounds.push(`min: ${rule.min}`);
              if (rule.max !== undefined) bounds.push(`max: ${rule.max}`);
              if (rule.operation === "map-entry-add-or-replace") {
                bounds.push(`add keys: ${Boolean(rule.additionalProperties)}`);
              }
              if (rule.allowObjectValues) {
                bounds.push("allowObjectValues: true");
              }
              if (rule.keyField) {
                bounds.push(`keyField: ${rule.keyField}`);
              }
              if (rule.allowRemove) {
                bounds.push("allowRemove: true");
              }

              const isRemoveObj = (v: unknown) =>
                Boolean(
                  v &&
                    typeof v === "object" &&
                    !Array.isArray(v) &&
                    (v as Record<string, unknown>).$op === "remove",
                );

              return (
                <div
                  key={rule.path}
                  className="rounded-lg border border-slate-200 bg-slate-50 p-3"
                >
                  <div className="flex items-center justify-between gap-2">
                    <label className="flex cursor-pointer items-center gap-2 text-xs font-semibold text-slate-800">
                      <input
                        id={`overlay-rule-${safeRuleId}`}
                        name={`ruleToggle${rule.path}`}
                        type="checkbox"
                        checked={enabled}
                        onChange={(e) => toggleRule(rule, e.target.checked)}
                        className="h-4 w-4 accent-blue-700"
                      />
                      <span className="font-mono">{rule.path}</span>
                      <span className="font-normal text-slate-500">
                        ({rule.operation})
                      </span>
                    </label>
                    {bounds.length > 0 && (
                      <span className="rounded-full bg-slate-200 px-2 py-0.5 text-[11px] font-mono text-slate-700">
                        {bounds.join(", ")}
                      </span>
                    )}
                  </div>

                  {enabled && (
                    <div className="mt-2.5">
                      {rule.operation === "replace-scalar" ? (
                        <div className="flex flex-col gap-2">
                          {isRemoveObj(curVal) ? (
                            <div className="flex items-center justify-between rounded-md border border-amber-200 bg-amber-50 px-2.5 py-1.5 text-xs text-amber-800">
                              <span className="font-mono font-semibold">
                                {'{"$op": "remove"}'} (removes scalar field)
                              </span>
                              <button
                                type="button"
                                onClick={() =>
                                  setChanges((prev) =>
                                    setAtTokens(prev, tokens, cloneJSON(baseVal ?? "")),
                                  )
                                }
                                className="rounded border border-amber-300 bg-white px-2 py-0.5 font-medium text-amber-800 hover:bg-amber-100"
                              >
                                Restore Value
                              </button>
                            </div>
                          ) : Array.isArray(scalarSchema?.enum) ? (
                            <select
                              id={`overlay-val-${safeRuleId}`}
                              name={`ruleVal${rule.path}`}
                              value={String(curVal ?? baseVal ?? "")}
                              onChange={(e) =>
                                setChanges((prev) =>
                                  setAtTokens(prev, tokens, e.target.value),
                                )
                              }
                              className="w-full rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-sm"
                            >
                              {scalarSchema.enum.map((ev) => (
                                <option key={String(ev)} value={String(ev)}>
                                  {String(ev)}
                                </option>
                              ))}
                            </select>
                          ) : scalarSchema?.type === "boolean" ? (
                            <input
                              id={`overlay-val-${safeRuleId}`}
                              name={`ruleVal${rule.path}`}
                              type="checkbox"
                              checked={Boolean(curVal ?? baseVal)}
                              onChange={(e) =>
                                setChanges((prev) =>
                                  setAtTokens(prev, tokens, e.target.checked),
                                )
                              }
                              className="h-4 w-4 accent-blue-700"
                            />
                          ) : (
                            <input
                              id={`overlay-val-${safeRuleId}`}
                              name={`ruleVal${rule.path}`}
                              type={
                                typeof baseVal === "number" ||
                                scalarSchema?.type === "integer" ||
                                scalarSchema?.type === "number" ||
                                rule.min !== undefined ||
                                rule.max !== undefined
                                  ? "number"
                                  : "text"
                              }
                              value={String(curVal ?? baseVal ?? "")}
                              onChange={(e) => {
                                const isNum =
                                  typeof baseVal === "number" ||
                                  scalarSchema?.type === "integer" ||
                                  scalarSchema?.type === "number" ||
                                  rule.min !== undefined ||
                                  rule.max !== undefined;
                                setChanges((prev) =>
                                  setAtTokens(
                                    prev,
                                    tokens,
                                    isNum ? Number(e.target.value) : e.target.value,
                                  ),
                                );
                              }}
                              className="w-full rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-sm font-mono"
                            />
                          )}
                          {rule.allowRemove && !isRemoveObj(curVal) && (
                            <div className="flex justify-end">
                              <button
                                type="button"
                                onClick={() =>
                                  setChanges((prev) =>
                                    setAtTokens(prev, tokens, { $op: "remove" }),
                                  )
                                }
                                className="rounded-md border border-amber-200 bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800 hover:bg-amber-100"
                              >
                                Set {"{\"$op\": \"remove\"}"}
                              </button>
                            </div>
                          )}
                        </div>
                      ) : rule.operation === "array-entry-upsert" ||
                        rule.operation === "array-entry-replace" ? (
                        <div className="flex flex-col gap-1.5">
                          <textarea
                            id={`overlay-array-${safeRuleId}`}
                            name={`ruleArray${rule.path}`}
                            rows={6}
                            value={
                              arrayDrafts[rule.path]?.text ??
                              JSON.stringify(curVal ?? [], null, 2)
                            }
                            placeholder={`[{"${rule.keyField ?? "id"}": "entry-1", ...}${
                              rule.allowRemove
                                ? `, {"${rule.keyField ?? "id"}": "old-entry", "$op": "remove"}`
                                : ""
                            }]`}
                            onChange={(e) => {
                              const raw = e.target.value;
                              try {
                                const parsed = JSON.parse(raw);
                                if (!Array.isArray(parsed)) {
                                  setArrayDrafts((prev) => ({
                                    ...prev,
                                    [rule.path]: {
                                      text: raw,
                                      error: "Must be a JSON array of keyed objects",
                                    },
                                  }));
                                  return;
                                }
                                setArrayDrafts((prev) => ({
                                  ...prev,
                                  [rule.path]: { text: raw },
                                }));
                                setChanges((prev) =>
                                  setAtTokens(prev, tokens, parsed),
                                );
                              } catch {
                                setArrayDrafts((prev) => ({
                                  ...prev,
                                  [rule.path]: { text: raw, error: "Invalid JSON" },
                                }));
                              }
                            }}
                            className="w-full rounded-md border border-slate-200 bg-white p-2 text-xs font-mono"
                          />
                          {arrayDrafts[rule.path]?.error && (
                            <span className="text-[11px] font-medium text-red-600">
                              {arrayDrafts[rule.path]?.error}
                            </span>
                          )}
                          <span className="text-[11px] text-slate-500">
                            Matched by <code className="font-mono">{rule.keyField}</code>
                            {rule.allowRemove
                              ? `; use {"${rule.keyField}": "...", "$op": "remove"} to delete.`
                              : "."}
                          </span>
                        </div>
                      ) : (
                        <div className="flex flex-col gap-2">
                          {Object.entries(
                            (curVal && typeof curVal === "object"
                              ? curVal
                              : {}) as Record<string, unknown>,
                          ).map(([ek, ev]) => {
                            const markedRemove = isRemoveObj(ev);
                            const isObjVal =
                              !markedRemove &&
                              ev !== null &&
                              typeof ev === "object" &&
                              !Array.isArray(ev);
                            const useJSONInput =
                              isObjVal || Boolean(rule.allowObjectValues && typeof (baseVal as Record<string, unknown> | undefined)?.[ek] === "object");
                            const isNum =
                              typeof ev === "number" ||
                              typeof (baseVal as Record<string, unknown> | undefined)?.[ek] === "number";
                            return (
                              <div
                                key={ek}
                                className="grid grid-cols-[1fr_1fr_auto_auto] items-center gap-2"
                              >
                                <code className="text-xs text-slate-700">{ek}</code>
                                {markedRemove ? (
                                  <span className="rounded-md border border-amber-200 bg-amber-50 px-2 py-1 text-xs font-mono text-amber-800">
                                    {"{\"$op\": \"remove\"}"}
                                  </span>
                                ) : useJSONInput ? (
                                  <textarea
                                    id={`overlay-map-${safeRuleId}-${ek.replace(/[^a-zA-Z0-9_-]/g, "_")}`}
                                    name={`ruleMap${rule.path}/${ek}`}
                                    rows={3}
                                    defaultValue={JSON.stringify(ev ?? {}, null, 2)}
                                    onChange={(e) => {
                                      try {
                                        const parsed = JSON.parse(e.target.value);
                                        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
                                          const nextMap = {
                                            ...((curVal as Record<string, unknown>) ?? {}),
                                            [ek]: parsed,
                                          };
                                          setChanges((prev) =>
                                            setAtTokens(prev, tokens, nextMap),
                                          );
                                        }
                                      } catch {
                                        // wait for valid JSON
                                      }
                                    }}
                                    className="rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-mono"
                                  />
                                ) : (
                                  <input
                                    id={`overlay-map-${safeRuleId}-${ek.replace(/[^a-zA-Z0-9_-]/g, "_")}`}
                                    name={`ruleMap${rule.path}/${ek}`}
                                    type={isNum ? "number" : "text"}
                                    value={String(ev ?? "")}
                                    onChange={(e) => {
                                      const nextMap = {
                                        ...((curVal as Record<string, unknown>) ?? {}),
                                        [ek]: isNum
                                          ? Number(e.target.value)
                                          : e.target.value,
                                      };
                                      setChanges((prev) =>
                                        setAtTokens(prev, tokens, nextMap),
                                      );
                                    }}
                                    className="rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-mono"
                                  />
                                )}
                                {rule.allowRemove ? (
                                  <button
                                    type="button"
                                    onClick={() => {
                                      const baseMapVal = (baseVal as Record<string, unknown> | undefined)?.[ek];
                                      const nextMap = {
                                        ...((curVal as Record<string, unknown>) ?? {}),
                                        [ek]: markedRemove
                                          ? (baseMapVal ?? "")
                                          : { $op: "remove" },
                                      };
                                      setChanges((prev) =>
                                        setAtTokens(prev, tokens, nextMap),
                                      );
                                    }}
                                    className="rounded-md border border-amber-200 bg-amber-50 px-2 py-1 text-[11px] font-medium text-amber-800 hover:bg-amber-100"
                                  >
                                    {markedRemove ? "Undo" : "Remove"}
                                  </button>
                                ) : (
                                  <span />
                                )}
                                <button
                                  type="button"
                                  onClick={() => {
                                    const nextMap = {
                                      ...((curVal as Record<string, unknown>) ?? {}),
                                    };
                                    delete nextMap[ek];
                                    if (Object.keys(nextMap).length === 0) {
                                      toggleRule(rule, false);
                                    } else {
                                      setChanges((prev) =>
                                        setAtTokens(prev, tokens, nextMap),
                                      );
                                    }
                                  }}
                                  className="rounded-md border border-slate-200 bg-white p-1 text-slate-500 hover:text-red-600"
                                >
                                  <Trash2 className="h-3.5 w-3.5" />
                                </button>
                              </div>
                            );
                          })}
                          {rule.operation === "map-entry-add-or-replace" &&
                            rule.additionalProperties && (
                              <div className="grid grid-cols-[1fr_1fr_auto] items-center gap-2 pt-1">
                                <input
                                  id={`overlay-newkey-${safeRuleId}`}
                                  name={`newKey${rule.path}`}
                                  type="text"
                                  placeholder="new key"
                                  value={newKeyDraft[rule.path]?.key ?? ""}
                                  onChange={(e) =>
                                    setNewKeyDraft((prev) => ({
                                      ...prev,
                                      [rule.path]: {
                                        key: e.target.value,
                                        val: prev[rule.path]?.val ?? "",
                                      },
                                    }))
                                  }
                                  className="rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-mono"
                                />
                                <input
                                  id={`overlay-newval-${safeRuleId}`}
                                  name={`newVal${rule.path}`}
                                  type="text"
                                  placeholder="value"
                                  value={newKeyDraft[rule.path]?.val ?? ""}
                                  onChange={(e) =>
                                    setNewKeyDraft((prev) => ({
                                      ...prev,
                                      [rule.path]: {
                                        key: prev[rule.path]?.key ?? "",
                                        val: e.target.value,
                                      },
                                    }))
                                  }
                                  className="rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-mono"
                                />
                                <button
                                  type="button"
                                  onClick={() => {
                                    const draft = newKeyDraft[rule.path];
                                    if (!draft?.key.trim()) return;
                                    let entryVal: unknown = draft.val;
                                    if (rule.allowObjectValues && draft.val.trim().startsWith("{")) {
                                      try {
                                        const parsed = JSON.parse(draft.val);
                                        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
                                          entryVal = parsed;
                                        }
                                      } catch {
                                        return;
                                      }
                                    }
                                    const nextMap = {
                                      ...((curVal as Record<string, unknown>) ?? {}),
                                      [draft.key.trim()]: entryVal,
                                    };
                                    setChanges((prev) =>
                                      setAtTokens(prev, tokens, nextMap),
                                    );
                                    setNewKeyDraft((prev) => ({
                                      ...prev,
                                      [rule.path]: { key: "", val: "" },
                                    }));
                                  }}
                                  className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                                >
                                  <Plus className="h-3.5 w-3.5" /> Add
                                </button>
                              </div>
                            )}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })
          )}

          <div className="mt-1 flex items-start gap-2 rounded-lg border border-dashed border-slate-300 bg-slate-50 p-3 text-xs text-slate-600">
            <Lock className="mt-0.5 h-4 w-4 shrink-0 text-slate-500" />
            <span>
              <strong>Protected by Core Policy:</strong> Typed references (
              <code className="font-mono">{refPaths.join(", ") || "none"}</code>
              ), unkeyed arrays, raw <code className="font-mono">null</code> deletions, and
              undeclared schema fields are locked and cannot be overridden.
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <JsonCodeBox
            title="Generated Overlay JSON"
            value={overlayEnvelope}
            downloadName={`${ovID || "overlay"}_v${ovVersion || "1.0.0"}.json`}
          />
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={() => void submitOverlay(true)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-50"
            >
              <ShieldCheck className="h-4 w-4" /> Dry-Run Overlay
            </button>
            <button
              type="button"
              onClick={() => void submitOverlay(false)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-700 px-3.5 py-2 text-xs font-semibold text-white hover:bg-blue-800"
            >
              <Save className="h-4 w-4" /> Save Overlay
            </button>
          </div>
          {banner && <ErrorBanner kind={banner.kind} message={banner.message} />}
        </div>
      </div>

      {dryRunResult && (
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="mb-3 text-sm font-semibold text-slate-900">
            Overlay Dry-Run Impact (Field Diff vs. Base)
          </h2>
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50 text-[11px] uppercase text-slate-500">
                  <th className="px-2.5 py-2">Pointer</th>
                  <th className="px-2.5 py-2">Op</th>
                  <th className="px-2.5 py-2">Before (base)</th>
                  <th className="px-2.5 py-2">After (overlay)</th>
                </tr>
              </thead>
              <tbody>
                {(dryRunResult.fieldChanges ?? []).map((fc) => (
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
      )}
    </div>
  );
}
