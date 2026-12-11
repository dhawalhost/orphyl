import { useEffect, useId, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  LayoutTemplate,
  Play,
  XCircle,
} from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { OverlayPicker } from "@/components/OverlayPicker";
import { ProvenanceList } from "@/components/ProvenanceList";
import { ScopeEditor } from "@/components/ScopeEditor";
import { EmptyState } from "@/components/layout/EmptyState";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { apiRequest, parsePointer } from "@/lib/api";
import { cn } from "@/lib/utils";
import type {
  DefinitionItem,
  Scope,
  UIEvaluateResponse,
  WorkspaceResponse,
} from "@/types/api";

interface UIViewProps {
  workspace: WorkspaceResponse;
}

export function isUIDefinition(d: DefinitionItem): boolean {
  if (d.kind === "ui_spec") return true;
  const spec = d.definition.spec;
  return (
    typeof spec === "object" &&
    spec !== null &&
    typeof spec.title === "string" &&
    Array.isArray(spec.fields)
  );
}

const PRESETS: Array<{ label: string; payload: Record<string, unknown> }> = [
  {
    label: "Individual US",
    payload: {
      accountType: "individual",
      contactEmail: "alice@example.com",
      country: "US",
    },
  },
  {
    label: "Business EU Invalid VAT",
    payload: {
      accountType: "business",
      contactEmail: "ops@eu.de",
      country: "NL",
      companyName: "Acme BV",
      creditLimit: 15000,
      vatNumber: "INVALID",
    },
  },
  {
    label: "Business EU Valid",
    payload: {
      accountType: "business",
      contactEmail: "ops@eu.de",
      country: "NL",
      companyName: "Acme BV",
      creditLimit: 15000,
      vatNumber: "NL12345678B01",
      riskOverrideNote: "Approved enterprise customer",
    },
  },
];

function widthClass(width: string): string {
  switch (width) {
    case "half":
      return "md:col-span-6";
    case "third":
      return "md:col-span-4";
    case "quarter":
      return "md:col-span-3";
    default:
      return "md:col-span-12";
  }
}

function optionValuesEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (
    a !== null &&
    b !== null &&
    (typeof a === "object" || typeof b === "object")
  ) {
    try {
      return JSON.stringify(a) === JSON.stringify(b);
    } catch {
      return false;
    }
  }
  return false;
}

function setAtJsonPointer(
  root: Record<string, unknown>,
  pointer: string,
  value: unknown,
): Record<string, unknown> {
  const tokens = pointer.startsWith("/") ? parsePointer(pointer) : [pointer];
  if (tokens.length === 0) {
    return root;
  }
  const clonedRoot: Record<string, unknown> = { ...root };
  let cursor: Record<string, unknown> = clonedRoot;
  for (let i = 0; i < tokens.length - 1; i++) {
    const tok = tokens[i];
    const existing = cursor[tok];
    const nextObj =
      existing && typeof existing === "object" && !Array.isArray(existing)
        ? { ...(existing as Record<string, unknown>) }
        : {};
    cursor[tok] = nextObj;
    cursor = nextObj;
  }
  cursor[tokens[tokens.length - 1]] = value;
  return clonedRoot;
}

function isSafeHref(href?: string): boolean {
  if (!href || /[\s]/.test(href) || href.startsWith("//")) {
    return false;
  }
  if (href.startsWith("/") || href.startsWith("#")) {
    return true;
  }
  const lower = href.toLowerCase();
  return (
    (lower.startsWith("http://") && href.length > 7) ||
    (lower.startsWith("https://") && href.length > 8) ||
    (lower.startsWith("mailto:") && href.length > 7)
  );
}

export function UIView({ workspace }: UIViewProps) {
  const candidates = useMemo(() => {
    const uiDefs = workspace.definitions.filter(isUIDefinition);
    return uiDefs.length > 0 ? uiDefs : workspace.definitions;
  }, [workspace.definitions]);

  const idPrefix = useId();
  const evalSeqRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);
  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [inputText, setInputText] = useState(
    JSON.stringify(PRESETS[0].payload, null, 2),
  );
  const [result, setResult] = useState<UIEvaluateResponse | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    if (!candidates.some((d) => d.ref === root)) {
      setRoot(candidates[0]?.ref ?? "");
    }
  }, [candidates, root]);

  useEffect(() => {
    const valid = new Set(workspace.overlays.map((o) => o.key));
    setSelectedOverlays((prev) => {
      const next = prev.filter((k) => valid.has(k));
      return next.length === prev.length ? prev : next;
    });
  }, [workspace.overlays]);

  function toggleOverlay(key: string, ovScope?: Scope) {
    const alreadySelected = selectedOverlays.includes(key);
    setSelectedOverlays((prev) =>
      alreadySelected ? prev.filter((k) => k !== key) : [...prev, key],
    );
    if (!alreadySelected && ovScope) {
      setScope((cur) => {
        const next = { ...cur };
        for (const [k, v] of Object.entries(ovScope)) {
          if (!next[k] && v) next[k] = v;
        }
        return next;
      });
    }
  }

  async function runEvaluate(overridePayload?: Record<string, unknown>) {
    setError("");
    let parsedInput: unknown;
    if (overridePayload !== undefined) {
      parsedInput = overridePayload;
    } else {
      try {
        parsedInput = JSON.parse(inputText);
      } catch (err) {
        setError(
          `Invalid JSON input: ${err instanceof Error ? err.message : String(err)}`,
        );
        return;
      }
    }

    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    const seq = ++evalSeqRef.current;

    setLoading(true);
    try {
      const res = await apiRequest<UIEvaluateResponse>("/api/v1/ui/evaluate", {
        method: "POST",
        signal: controller.signal,
        body: JSON.stringify({
          root,
          scope,
          overlayKeys: selectedOverlays,
          input: parsedInput,
        }),
      });
      if (seq !== evalSeqRef.current) return;
      setResult(res);
    } catch (err) {
      if (
        (err instanceof DOMException && err.name === "AbortError") ||
        seq !== evalSeqRef.current
      ) {
        return;
      }
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (seq === evalSeqRef.current) {
        setLoading(false);
      }
    }
  }

  function updatePreviewField(fieldName: string, nextVal: unknown) {
    let curObj: Record<string, unknown> = {};
    try {
      const parsed = JSON.parse(inputText);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        curObj = parsed as Record<string, unknown>;
      }
    } catch {
      // fallback to empty object
    }
    const nextObj = setAtJsonPointer(curObj, fieldName, nextVal);
    setInputText(JSON.stringify(nextObj, null, 2));
    void runEvaluate(nextObj);
  }

  const visibleSections = (result?.sections ?? []).filter((s) => s.visible);
  const visibleFields = (result?.fields ?? []).filter(
    (f) => f.visible && f.type !== "hidden",
  );
  const hiddenSectionFields = visibleFields.filter((f) => !f.section);
  const visibleActions = (result?.actions ?? []).filter((a) => a.visible);

  function renderFieldGroup(fields: typeof visibleFields) {
    return (
      <div className="grid grid-cols-1 gap-3 md:grid-cols-12">
        {fields.map((f) => {
          const ctrlId = `${idPrefix}-preview-${f.id}`;
          const ctrlName = `preview_${f.id}`;
          const strVal =
            f.value === undefined || f.value === null ? "" : String(f.value);
          const hasErrors = Boolean(f.errors?.length);
          const hasWarnings = Boolean(f.warnings?.length);

          return (
            <div key={f.id} className={cn("col-span-1", widthClass(f.width))}>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={ctrlId} className="text-xs">
                  {f.label || f.id}
                  {f.required && (
                    <span className="ml-0.5 text-rose-600 dark:text-rose-400">
                      *
                    </span>
                  )}
                </Label>

                {f.type === "display" ? (
                  <div
                    id={ctrlId}
                    className="rounded-md border border-border bg-surface-subtle px-2.5 py-2 font-mono text-xs text-foreground"
                  >
                    {strVal || "-"}
                  </div>
                ) : f.type === "boolean" ? (
                  <label
                    htmlFor={ctrlId}
                    className="flex cursor-pointer items-center gap-2.5 rounded-md border border-border bg-card px-2.5 py-2 text-xs"
                  >
                    <Switch
                      id={ctrlId}
                      disabled={f.disabled || f.readOnly}
                      checked={Boolean(f.value)}
                      onCheckedChange={(checked) =>
                        updatePreviewField(f.name, checked)
                      }
                    />
                    <span className="text-muted-foreground">
                      {f.helpText || f.id}
                    </span>
                  </label>
                ) : f.type === "select" ? (
                  (() => {
                    const opts = f.options ?? [];
                    const selectedIdx = opts.findIndex((opt) =>
                      optionValuesEqual(opt.value, f.value),
                    );
                    return (
                      <NativeSelect
                        id={ctrlId}
                        name={ctrlName}
                        disabled={f.disabled || f.readOnly}
                        value={selectedIdx >= 0 ? String(selectedIdx) : ""}
                        onChange={(e) => {
                          if (e.target.value === "") {
                            updatePreviewField(f.name, null);
                            return;
                          }
                          const opt = opts[Number(e.target.value)];
                          if (opt) {
                            updatePreviewField(f.name, opt.value);
                          }
                        }}
                        className={cn(
                          hasErrors && "border-rose-500 bg-rose-500/5",
                        )}
                      >
                        <option value="">-- select --</option>
                        {opts.map((opt, idx) => (
                          <option
                            key={idx}
                            value={String(idx)}
                            disabled={opt.disabled}
                          >
                            {opt.label}
                          </option>
                        ))}
                      </NativeSelect>
                    );
                  })()
                ) : f.type === "multiselect" ? (
                  <div
                    id={ctrlId}
                    className={cn(
                      "flex flex-wrap gap-2 rounded-md border p-2",
                      hasErrors
                        ? "border-rose-500 bg-rose-500/5"
                        : "border-border bg-card",
                    )}
                  >
                    {(f.options ?? []).length === 0 ? (
                      <span className="text-xs text-muted-foreground">
                        No options available
                      </span>
                    ) : (
                      (f.options ?? []).map((opt, idx) => {
                        const selectedArr = Array.isArray(f.value)
                          ? f.value
                          : [];
                        const isChecked = selectedArr.some((v) =>
                          optionValuesEqual(v, opt.value),
                        );
                        const chipId = `${ctrlId}-${idx}`;
                        return (
                          <label
                            key={idx}
                            htmlFor={chipId}
                            className={cn(
                              "inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs transition-colors",
                              opt.disabled || f.disabled || f.readOnly
                                ? "cursor-not-allowed border-border bg-surface-subtle text-muted-foreground opacity-60"
                                : isChecked
                                  ? "cursor-pointer border-primary/40 bg-primary/10 text-accent-text"
                                  : "cursor-pointer border-border bg-surface-subtle text-foreground hover:bg-surface-hover",
                            )}
                          >
                            <input
                              id={chipId}
                              name={ctrlName}
                              type="checkbox"
                              disabled={
                                f.disabled || f.readOnly || Boolean(opt.disabled)
                              }
                              checked={isChecked}
                              onChange={() => {
                                const opts = f.options ?? [];
                                const kept = selectedArr.filter(
                                  (v) =>
                                    !opts.some((o) =>
                                      optionValuesEqual(o.value, v),
                                    ),
                                );
                                const orderedSelected = opts
                                  .filter((o) => {
                                    const matchThis = optionValuesEqual(
                                      o.value,
                                      opt.value,
                                    );
                                    const wasSelected = selectedArr.some((v) =>
                                      optionValuesEqual(v, o.value),
                                    );
                                    return matchThis ? !isChecked : wasSelected;
                                  })
                                  .map((o) => o.value);
                                updatePreviewField(f.name, [
                                  ...orderedSelected,
                                  ...kept,
                                ]);
                              }}
                              className="h-3.5 w-3.5 accent-[var(--primary)]"
                            />
                            <span>{opt.label}</span>
                          </label>
                        );
                      })
                    )}
                  </div>
                ) : f.type === "textarea" ? (
                  <Textarea
                    id={ctrlId}
                    name={ctrlName}
                    rows={3}
                    disabled={f.disabled}
                    readOnly={f.readOnly}
                    placeholder={f.placeholder}
                    value={strVal}
                    onChange={(e) => updatePreviewField(f.name, e.target.value)}
                    className={cn(
                      hasErrors && "border-rose-500 bg-rose-500/5",
                    )}
                  />
                ) : (
                  <Input
                    id={ctrlId}
                    name={ctrlName}
                    type={
                      f.type === "number" || f.type === "integer"
                        ? "number"
                        : f.type === "password" ||
                            f.type === "email" ||
                            f.type === "date"
                          ? f.type
                          : "text"
                    }
                    disabled={f.disabled}
                    readOnly={f.readOnly}
                    placeholder={f.placeholder}
                    value={strVal}
                    onChange={(e) => {
                      if (f.type === "number" || f.type === "integer") {
                        const raw = e.target.value;
                        updatePreviewField(
                          f.name,
                          raw === "" ? null : Number(raw),
                        );
                      } else {
                        updatePreviewField(f.name, e.target.value);
                      }
                    }}
                    className={cn(
                      hasErrors && "border-rose-500 bg-rose-500/5",
                    )}
                  />
                )}

                {f.helpText && f.type !== "boolean" && (
                  <span className="text-[11px] text-muted-foreground">
                    {f.helpText}
                  </span>
                )}
                {hasErrors &&
                  f.errors?.map((msg, idx) => (
                    <span
                      key={idx}
                      className="flex items-center gap-1 text-[11px] font-medium text-rose-600 dark:text-rose-400"
                    >
                      <XCircle className="h-3 w-3 shrink-0" />
                      {msg}
                    </span>
                  ))}
                {hasWarnings &&
                  f.warnings?.map((msg, idx) => (
                    <span
                      key={idx}
                      className="flex items-center gap-1 text-[11px] font-medium text-amber-600 dark:text-amber-400"
                    >
                      <AlertTriangle className="h-3 w-3 shrink-0" />
                      {msg}
                    </span>
                  ))}
              </div>
            </div>
          );
        })}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-5">
      <PageHeader
        headingAs="h1"
        title="Dynamic UI Playground"
        description="Evaluate versioned UI specs and overlays against runtime state to inspect dynamic visibility, calculated defaults, validations, live form preview, and field/parameter provenance."
      />

      <ErrorBanner kind="error" message={error} />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ui-root">UI Spec Definition</Label>
            <NativeSelect
              id="ui-root"
              name="uiRoot"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
              className="font-mono"
            >
              {candidates.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref}
                  {isUIDefinition(d) ? "" : " (non-ui)"}
                </option>
              ))}
            </NativeSelect>
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

          <Button
            type="button"
            disabled={!root || loading}
            onClick={() => void runEvaluate()}
            className="lg:mt-5"
          >
            <Play className="h-4 w-4" />
            {loading ? "Evaluating..." : "Evaluate UI"}
          </Button>
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <CardTitle className="text-sm">Runtime State JSON Input</CardTitle>
              <div className="flex flex-wrap gap-1">
                {PRESETS.map((preset) => (
                  <Button
                    key={preset.label}
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={() =>
                      setInputText(JSON.stringify(preset.payload, null, 2))
                    }
                  >
                    {preset.label}
                  </Button>
                ))}
              </div>
            </div>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <Textarea
              id="ui-input"
              name="uiInput"
              rows={11}
              mono
              value={inputText}
              onChange={(e) => setInputText(e.target.value)}
              className="bg-surface-subtle text-xs"
            />
            <OverlayPicker
              overlays={workspace.overlays}
              selectedOverlays={selectedOverlays}
              onToggle={toggleOverlay}
            />
          </CardContent>
        </Card>

        <Card>
          <CardContent className="flex flex-col gap-3 p-4">
            {!result ? (
              <EmptyState
                icon={<LayoutTemplate className="h-5 w-5" />}
                title="No UI spec evaluated yet"
                description="Click Evaluate UI to render the live interactive preview and inspect resolved field states, validations, and provenance."
              />
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h2 className="text-sm font-semibold text-foreground">
                      {result.title}
                    </h2>
                    {result.description && (
                      <p className="text-xs text-muted-foreground">
                        {result.description}
                      </p>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant="mono">{result.layout}</Badge>
                    {result.valid ? (
                      <Badge variant="success" className="gap-1">
                        <CheckCircle2 className="h-3.5 w-3.5" />
                        Valid
                      </Badge>
                    ) : (
                      <Badge variant="destructive" className="gap-1">
                        <XCircle className="h-3.5 w-3.5" />
                        {result.errors?.length ?? 0} error(s)
                      </Badge>
                    )}
                  </div>
                </div>

                <div className="flex flex-col gap-4 rounded-lg border border-border bg-surface-subtle p-3.5">
                  {hiddenSectionFields.length > 0 &&
                    renderFieldGroup(hiddenSectionFields)}

                  {visibleSections.map((sec) => {
                    const secFields = visibleFields.filter(
                      (f) => f.section === sec.id,
                    );
                    if (secFields.length === 0) return null;
                    return (
                      <div
                        key={sec.id}
                        className="rounded-lg border border-border bg-card p-3"
                      >
                        <div className="mb-2.5">
                          <h3 className="text-xs font-bold uppercase tracking-wide text-muted-foreground">
                            {sec.title || sec.id}
                          </h3>
                          {sec.description && (
                            <p className="text-[11px] text-muted-foreground">
                              {sec.description}
                            </p>
                          )}
                        </div>
                        {renderFieldGroup(secFields)}
                      </div>
                    );
                  })}

                  {visibleActions.length > 0 && (
                    <div className="flex flex-wrap justify-end gap-2 pt-1">
                      {visibleActions.map((act) => {
                        const variant =
                          act.variant === "primary"
                            ? "default"
                            : act.variant === "danger"
                              ? "destructive"
                              : act.variant === "ghost"
                                ? "ghost"
                                : "outline";
                        if (
                          act.kind === "link" &&
                          !act.disabled &&
                          isSafeHref(act.href)
                        ) {
                          return (
                            <a
                              key={act.id}
                              href={act.href}
                              target="_blank"
                              rel="noopener noreferrer"
                              className={buttonVariants({ variant, size: "sm" })}
                            >
                              {act.label || act.id}
                            </a>
                          );
                        }
                        return (
                          <Button
                            key={act.id}
                            type="button"
                            variant={variant}
                            size="sm"
                            disabled={act.disabled}
                            onClick={
                              act.kind === "reset"
                                ? () => {
                                    setInputText("{}");
                                    void runEvaluate({});
                                  }
                                : undefined
                            }
                          >
                            {act.label || act.id}
                          </Button>
                        );
                      })}
                    </div>
                  )}
                </div>

                <JsonCodeBox
                  title="Effective Values"
                  value={result.values ?? {}}
                  downloadName="ui-values.json"
                  maxHeightClass="max-h-48"
                />

                <ProvenanceList
                  title="UI Spec Field Provenance"
                  provenance={result.fieldProvenance}
                />

                <ProvenanceList
                  title="Parameter Provenance Used in UI"
                  provenance={result.parameterProvenance}
                />
              </>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
