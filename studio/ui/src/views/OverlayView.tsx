import { useEffect, useState } from "react";
import { Lock, Plus, Save, ShieldCheck, Trash2 } from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { ScopeEditor } from "@/components/ScopeEditor";
import { PageHeader } from "@/components/layout/PageHeader";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import {
  apiRequest,
  cloneJSON,
  deleteAtTokens,
  findSubSchema,
  getAtTokens,
  parsePointer,
  setAtTokens,
} from "@/lib/api";
import type {
  Kind,
  OverlayAuthorResponse,
  OverrideRule,
  Scope,
  WorkspaceResponse,
} from "@/types/api";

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
    <div className="space-y-6">
      <PageHeader
        eyebrow="Workspace · Scoped Overrides"
        headingAs="h1"
        title="Bounded Scoped Overlay Builder"
        description="Exposes only extension points explicitly declared in Kind.Spec.Overrides with min/max guardrails and dry-run provenance."
      />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-5 lg:grid-cols-[1.5fr_1fr_0.7fr_1.4fr] lg:items-start">
          <div className="space-y-1.5">
            <Label htmlFor="overlay-target">Target Definition</Label>
            <NativeSelect
              id="overlay-target"
              name="overlayTarget"
              value={targetRef}
              onChange={(e) => setTargetRef(e.target.value)}
              className="font-mono"
            >
              {workspace.definitions.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref} (kindVersion {d.kindVersion})
                </option>
              ))}
            </NativeSelect>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="overlay-id">Overlay ID</Label>
            <Input
              id="overlay-id"
              name="overlayId"
              type="text"
              value={ovID}
              onChange={(e) => setOvID(e.target.value)}
              className="font-mono"
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="overlay-version">Version</Label>
            <Input
              id="overlay-version"
              name="overlayVersion"
              type="text"
              value={ovVersion}
              onChange={(e) => setOvVersion(e.target.value)}
              className="font-mono"
            />
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" defaultValue="eu" />
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Allowed Override Extension Points</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            {!(kind?.spec.overrides?.length) ? (
              <p className="text-xs text-muted-foreground">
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
                    className="rounded-lg border border-border bg-surface-subtle p-3.5"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <label className="flex cursor-pointer items-center gap-2 text-xs font-semibold text-foreground">
                        <input
                          id={`overlay-rule-${safeRuleId}`}
                          name={`ruleToggle${rule.path}`}
                          type="checkbox"
                          checked={enabled}
                          onChange={(e) => toggleRule(rule, e.target.checked)}
                          className="h-4 w-4 accent-primary"
                        />
                        <span className="font-mono">{rule.path}</span>
                        <span className="font-normal text-muted-foreground">({rule.operation})</span>
                      </label>
                      {bounds.length > 0 && (
                        <Badge variant="mono" className="text-[11px]">
                          {bounds.join(", ")}
                        </Badge>
                      )}
                    </div>

                    {enabled && (
                      <div className="mt-3">
                        {rule.operation === "replace-scalar" ? (
                          <div className="flex flex-col gap-2">
                            {isRemoveObj(curVal) ? (
                              <Alert variant="warning">
                                <span className="font-mono font-semibold">
                                  {'{"$op": "remove"}'} (removes scalar field)
                                </span>
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="xs"
                                  onClick={() =>
                                    setChanges((prev) =>
                                      setAtTokens(prev, tokens, cloneJSON(baseVal ?? "")),
                                    )
                                  }
                                >
                                  Restore Value
                                </Button>
                              </Alert>
                            ) : Array.isArray(scalarSchema?.enum) ? (
                              <NativeSelect
                                id={`overlay-val-${safeRuleId}`}
                                name={`ruleVal${rule.path}`}
                                value={String(curVal ?? baseVal ?? "")}
                                onChange={(e) =>
                                  setChanges((prev) => setAtTokens(prev, tokens, e.target.value))
                                }
                              >
                                {scalarSchema.enum.map((ev) => (
                                  <option key={String(ev)} value={String(ev)}>
                                    {String(ev)}
                                  </option>
                                ))}
                              </NativeSelect>
                            ) : scalarSchema?.type === "boolean" ? (
                              <div className="flex items-center justify-between rounded-lg border border-border bg-card px-3 py-2 text-xs">
                                <span>Value</span>
                                <Switch
                                  id={`overlay-val-${safeRuleId}`}
                                  checked={Boolean(curVal ?? baseVal)}
                                  onCheckedChange={(checked) =>
                                    setChanges((prev) => setAtTokens(prev, tokens, checked))
                                  }
                                />
                              </div>
                            ) : (
                              <Input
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
                                className="font-mono"
                              />
                            )}
                            {rule.allowRemove && !isRemoveObj(curVal) && (
                              <div className="flex justify-end">
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="xs"
                                  onClick={() =>
                                    setChanges((prev) =>
                                      setAtTokens(prev, tokens, { $op: "remove" }),
                                    )
                                  }
                                >
                                  Set {'{"$op": "remove"}'}
                                </Button>
                              </div>
                            )}
                          </div>
                        ) : rule.operation === "array-entry-upsert" ||
                          rule.operation === "array-entry-replace" ? (
                          <div className="flex flex-col gap-1.5">
                            <Textarea
                              id={`overlay-array-${safeRuleId}`}
                              name={`ruleArray${rule.path}`}
                              mono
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
                                  setChanges((prev) => setAtTokens(prev, tokens, parsed));
                                } catch {
                                  setArrayDrafts((prev) => ({
                                    ...prev,
                                    [rule.path]: { text: raw, error: "Invalid JSON" },
                                  }));
                                }
                              }}
                            />
                            {arrayDrafts[rule.path]?.error && (
                              <span className="text-[11px] font-medium text-rose-500">
                                {arrayDrafts[rule.path]?.error}
                              </span>
                            )}
                            <span className="text-[11px] text-muted-foreground">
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
                                isObjVal ||
                                Boolean(
                                  rule.allowObjectValues &&
                                    typeof (baseVal as Record<string, unknown> | undefined)?.[ek] === "object",
                                );
                              const isNum =
                                typeof ev === "number" ||
                                typeof (baseVal as Record<string, unknown> | undefined)?.[ek] === "number";
                              return (
                                <div
                                  key={ek}
                                  className="grid grid-cols-[1fr_1fr_auto_auto] items-center gap-2"
                                >
                                  <code className="text-xs text-foreground">{ek}</code>
                                  {markedRemove ? (
                                    <Badge variant="warning" className="font-mono">
                                      {'{"$op": "remove"}'}
                                    </Badge>
                                  ) : useJSONInput ? (
                                    <Textarea
                                      id={`overlay-map-${safeRuleId}-${ek.replace(/[^a-zA-Z0-9_-]/g, "_")}`}
                                      name={`ruleMap${rule.path}/${ek}`}
                                      mono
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
                                            setChanges((prev) => setAtTokens(prev, tokens, nextMap));
                                          }
                                        } catch {
                                          // wait for valid JSON
                                        }
                                      }}
                                    />
                                  ) : (
                                    <Input
                                      id={`overlay-map-${safeRuleId}-${ek.replace(/[^a-zA-Z0-9_-]/g, "_")}`}
                                      name={`ruleMap${rule.path}/${ek}`}
                                      type={isNum ? "number" : "text"}
                                      value={String(ev ?? "")}
                                      onChange={(e) => {
                                        const nextMap = {
                                          ...((curVal as Record<string, unknown>) ?? {}),
                                          [ek]: isNum ? Number(e.target.value) : e.target.value,
                                        };
                                        setChanges((prev) => setAtTokens(prev, tokens, nextMap));
                                      }}
                                      className="h-8 font-mono"
                                    />
                                  )}
                                  {rule.allowRemove ? (
                                    <Button
                                      type="button"
                                      variant="outline"
                                      size="xs"
                                      onClick={() => {
                                        const baseMapVal = (baseVal as Record<string, unknown> | undefined)?.[ek];
                                        const nextMap = {
                                          ...((curVal as Record<string, unknown>) ?? {}),
                                          [ek]: markedRemove ? (baseMapVal ?? "") : { $op: "remove" },
                                        };
                                        setChanges((prev) => setAtTokens(prev, tokens, nextMap));
                                      }}
                                    >
                                      {markedRemove ? "Undo" : "Remove"}
                                    </Button>
                                  ) : (
                                    <span />
                                  )}
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon"
                                    onClick={() => {
                                      const nextMap = {
                                        ...((curVal as Record<string, unknown>) ?? {}),
                                      };
                                      delete nextMap[ek];
                                      if (Object.keys(nextMap).length === 0) {
                                        toggleRule(rule, false);
                                      } else {
                                        setChanges((prev) => setAtTokens(prev, tokens, nextMap));
                                      }
                                    }}
                                    className="h-8 w-8 text-muted-foreground hover:text-rose-500"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                  </Button>
                                </div>
                              );
                            })}
                            {rule.operation === "map-entry-add-or-replace" &&
                              rule.additionalProperties && (
                                <div className="grid grid-cols-[1fr_1fr_auto] items-center gap-2 pt-1">
                                  <Input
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
                                    className="h-8 font-mono"
                                  />
                                  <Input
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
                                    className="h-8 font-mono"
                                  />
                                  <Button
                                    type="button"
                                    variant="outline"
                                    size="xs"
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
                                      setChanges((prev) => setAtTokens(prev, tokens, nextMap));
                                      setNewKeyDraft((prev) => ({
                                        ...prev,
                                        [rule.path]: { key: "", val: "" },
                                      }));
                                    }}
                                  >
                                    <Plus className="h-3.5 w-3.5" /> Add
                                  </Button>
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

            <div className="mt-1 flex items-start gap-2 rounded-lg border border-dashed border-border bg-surface-subtle p-3.5 text-xs text-muted-foreground">
              <Lock className="mt-0.5 h-4 w-4 shrink-0" />
              <span>
                <strong className="text-foreground">Protected by Core Policy:</strong> Typed references (
                <code className="font-mono">{refPaths.join(", ") || "none"}</code>
                ), unkeyed arrays, raw <code className="font-mono">null</code> deletions, and undeclared schema fields are locked and cannot be overridden.
              </span>
            </div>
          </CardContent>
        </Card>

        <Card className="h-fit">
          <CardContent className="flex flex-col gap-4 p-5">
            <JsonCodeBox
              title="Generated Overlay JSON"
              value={overlayEnvelope}
              downloadName={`${ovID || "overlay"}_v${ovVersion || "1.0.0"}.json`}
            />
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" onClick={() => void submitOverlay(true)}>
                <ShieldCheck className="h-4 w-4" /> Dry-Run Overlay
              </Button>
              <Button type="button" onClick={() => void submitOverlay(false)}>
                <Save className="h-4 w-4" /> Save Overlay
              </Button>
            </div>
            {banner && <ErrorBanner kind={banner.kind} message={banner.message} />}
          </CardContent>
        </Card>
      </div>

      {dryRunResult && (
        <Card className="overflow-hidden">
          <CardHeader>
            <CardTitle>Overlay Dry-Run Impact (Field Diff vs. Base)</CardTitle>
          </CardHeader>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Pointer</TableHead>
                <TableHead>Op</TableHead>
                <TableHead>Before (base)</TableHead>
                <TableHead>After (overlay)</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(dryRunResult.fieldChanges ?? []).map((fc) => (
                <TableRow key={fc.path}>
                  <TableCell className="font-mono">{fc.path}</TableCell>
                  <TableCell>
                    <Badge variant="brand">{fc.op}</Badge>
                  </TableCell>
                  <TableCell className="font-mono text-muted-foreground">
                    {JSON.stringify(fc.before)}
                  </TableCell>
                  <TableCell className="font-mono">{JSON.stringify(fc.after)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
    </div>
  );
}
