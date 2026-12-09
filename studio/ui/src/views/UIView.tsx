import { useEffect, useId, useMemo, useRef, useState } from "react";
import { AlertTriangle, CheckCircle2, Play, XCircle } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { JsonCodeBox } from "../components/JsonCodeBox";
import { OverlayPicker } from "../components/OverlayPicker";
import { ProvenanceList } from "../components/ProvenanceList";
import { ScopeEditor } from "../components/ScopeEditor";
import { apiRequest, parsePointer } from "../lib/api";
import type {
  DefinitionItem,
  Scope,
  UIEvaluateResponse,
  WorkspaceResponse,
} from "../types/api";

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
            <div key={f.id} className={`col-span-1 ${widthClass(f.width)}`}>
              <div className="flex flex-col gap-1">
                <label
                  htmlFor={ctrlId}
                  className="text-xs font-semibold text-slate-700"
                >
                  {f.label || f.id}
                  {f.required && (
                    <span className="ml-0.5 text-red-600">*</span>
                  )}
                </label>

                {f.type === "display" ? (
                  <div
                    id={ctrlId}
                    className="rounded-lg border border-slate-200 bg-slate-100 px-2.5 py-2 font-mono text-xs text-slate-800"
                  >
                    {strVal || "-"}
                  </div>
                ) : f.type === "boolean" ? (
                  <label className="flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-xs">
                    <input
                      id={ctrlId}
                      name={ctrlName}
                      type="checkbox"
                      disabled={f.disabled || f.readOnly}
                      checked={Boolean(f.value)}
                      onChange={(e) =>
                        updatePreviewField(f.name, e.target.checked)
                      }
                      className="h-4 w-4 accent-blue-700"
                    />
                    <span className="text-slate-600">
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
                      <select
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
                        className={`rounded-lg border px-2.5 py-2 text-sm ${
                          hasErrors
                            ? "border-red-300 bg-red-50/40"
                            : "border-slate-200 bg-white"
                        } disabled:bg-slate-100`}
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
                      </select>
                    );
                  })()
                ) : f.type === "multiselect" ? (
                  <div
                    id={ctrlId}
                    className={`flex flex-wrap gap-2 rounded-lg border p-2 ${
                      hasErrors
                        ? "border-red-300 bg-red-50/40"
                        : "border-slate-200 bg-white"
                    }`}
                  >
                    {(f.options ?? []).length === 0 ? (
                      <span className="text-xs text-slate-400">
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
                            className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs ${
                              opt.disabled || f.disabled || f.readOnly
                                ? "cursor-not-allowed border-slate-200 bg-slate-100 text-slate-400"
                                : isChecked
                                  ? "cursor-pointer border-blue-300 bg-blue-50 text-blue-800"
                                  : "cursor-pointer border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100"
                            }`}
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
                              className="h-3.5 w-3.5 accent-blue-700"
                            />
                            <span>{opt.label}</span>
                          </label>
                        );
                      })
                    )}
                  </div>
                ) : f.type === "textarea" ? (
                  <textarea
                    id={ctrlId}
                    name={ctrlName}
                    rows={3}
                    disabled={f.disabled}
                    readOnly={f.readOnly}
                    placeholder={f.placeholder}
                    value={strVal}
                    onChange={(e) => updatePreviewField(f.name, e.target.value)}
                    className={`rounded-lg border px-2.5 py-2 text-sm ${
                      hasErrors ? "border-red-300 bg-red-50/40" : "border-slate-200 bg-white"
                    } disabled:bg-slate-100`}
                  />
                ) : (
                  <input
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
                    className={`rounded-lg border px-2.5 py-2 text-sm ${
                      hasErrors ? "border-red-300 bg-red-50/40" : "border-slate-200 bg-white"
                    } disabled:bg-slate-100`}
                  />
                )}

                {f.helpText && f.type !== "boolean" && (
                  <span className="text-[11px] text-slate-500">
                    {f.helpText}
                  </span>
                )}
                {hasErrors &&
                  f.errors?.map((msg, idx) => (
                    <span
                      key={idx}
                      className="flex items-center gap-1 text-[11px] font-medium text-red-700"
                    >
                      <XCircle className="h-3 w-3 shrink-0" />
                      {msg}
                    </span>
                  ))}
                {hasWarnings &&
                  f.warnings?.map((msg, idx) => (
                    <span
                      key={idx}
                      className="flex items-center gap-1 text-[11px] font-medium text-amber-700"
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
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Dynamic UI Playground
        </h1>
        <p className="text-sm text-slate-500">
          Evaluate versioned UI specs and overlays against runtime state to
          inspect dynamic visibility, calculated defaults, validations, live
          form preview, and field/parameter provenance.
        </p>
      </div>

      <ErrorBanner kind="error" message={error} />

      <div className="grid grid-cols-1 gap-4 rounded-xl border border-slate-200 bg-white p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            UI Spec Definition
          </span>
          <select
            id="ui-root"
            name="uiRoot"
            value={root}
            onChange={(e) => setRoot(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 font-mono text-sm"
          >
            {candidates.map((d) => (
              <option key={d.ref} value={d.ref}>
                {d.ref}
                {isUIDefinition(d) ? "" : " (non-ui)"}
              </option>
            ))}
          </select>
        </label>

        <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

        <button
          type="button"
          disabled={!root || loading}
          onClick={() => void runEvaluate()}
          className="mt-5 inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800 disabled:opacity-50"
        >
          <Play className="h-4 w-4" />
          {loading ? "Evaluating..." : "Evaluate UI"}
        </button>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-slate-900">
              Runtime State JSON Input
            </h2>
            <div className="flex flex-wrap gap-1">
              {PRESETS.map((preset) => (
                <button
                  key={preset.label}
                  type="button"
                  onClick={() =>
                    setInputText(JSON.stringify(preset.payload, null, 2))
                  }
                  className="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                >
                  {preset.label}
                </button>
              ))}
            </div>
          </div>
          <textarea
            id="ui-input"
            name="uiInput"
            rows={11}
            value={inputText}
            onChange={(e) => setInputText(e.target.value)}
            className="w-full rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs"
          />
          <OverlayPicker
            overlays={workspace.overlays}
            selectedOverlays={selectedOverlays}
            onToggle={toggleOverlay}
          />
        </div>

        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          {!result ? (
            <div className="py-12 text-center text-xs text-slate-500">
              Click <strong>Evaluate UI</strong> to render the live interactive
              preview and inspect resolved field states, validations, and
              provenance.
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h2 className="text-sm font-semibold text-slate-900">
                    {result.title}
                  </h2>
                  {result.description && (
                    <p className="text-xs text-slate-500">
                      {result.description}
                    </p>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-xs">
                  <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono font-semibold text-slate-700">
                    {result.layout}
                  </span>
                  {result.valid ? (
                    <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2.5 py-0.5 font-semibold text-emerald-700">
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      Valid
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1 rounded-full bg-red-50 px-2.5 py-0.5 font-semibold text-red-700">
                      <XCircle className="h-3.5 w-3.5" />
                      {result.errors?.length ?? 0} error(s)
                    </span>
                  )}
                </div>
              </div>

              <div className="flex flex-col gap-4 rounded-lg border border-slate-200 bg-slate-50/70 p-3.5">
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
                      className="rounded-lg border border-slate-200 bg-white p-3"
                    >
                      <div className="mb-2.5">
                        <h3 className="text-xs font-bold uppercase tracking-wide text-slate-600">
                          {sec.title || sec.id}
                        </h3>
                        {sec.description && (
                          <p className="text-[11px] text-slate-500">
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
                      const variantClass =
                        act.variant === "primary"
                          ? "bg-blue-700 text-white hover:bg-blue-800"
                          : act.variant === "danger"
                            ? "bg-red-600 text-white hover:bg-red-700"
                            : act.variant === "ghost"
                              ? "text-slate-600 hover:bg-slate-200"
                              : "border border-slate-200 bg-white text-slate-800 hover:bg-slate-100";
                      const baseClass = `rounded-lg px-3.5 py-1.5 text-xs font-semibold transition disabled:cursor-not-allowed disabled:opacity-45 ${variantClass}`;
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
                            className={`inline-flex items-center ${baseClass}`}
                          >
                            {act.label || act.id}
                          </a>
                        );
                      }
                      return (
                        <button
                          key={act.id}
                          type="button"
                          disabled={act.disabled}
                          onClick={
                            act.kind === "reset"
                              ? () => {
                                  setInputText("{}");
                                  void runEvaluate({});
                                }
                              : undefined
                          }
                          className={baseClass}
                        >
                          {act.label || act.id}
                        </button>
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
        </div>
      </div>
    </div>
  );
}
