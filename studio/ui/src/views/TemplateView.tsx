import { useEffect, useMemo, useState } from "react";
import { Check, Copy, Eye, Code2, Play } from "lucide-react";
import { ErrorBanner } from "../components/ErrorBanner";
import { OverlayPicker } from "../components/OverlayPicker";
import { ProvenanceList } from "../components/ProvenanceList";
import { ScopeEditor } from "../components/ScopeEditor";
import { apiRequest } from "../lib/api";
import type {
  DefinitionItem,
  Scope,
  TemplateRenderResponse,
  WorkspaceResponse,
} from "../types/api";

interface TemplateViewProps {
  workspace: WorkspaceResponse;
}

export function isTemplateDefinition(d: DefinitionItem): boolean {
  if (d.kind === "template_spec") return true;
  const spec = d.definition.spec;
  if (typeof spec !== "object" || spec === null) return false;
  return (
    typeof spec.body === "string" ||
    (typeof spec.parts === "object" &&
      spec.parts !== null &&
      !Array.isArray(spec.parts))
  );
}

const DEFAULT_INPUT = JSON.stringify(
  {
    orderId: "ord-888",
    customerName: "Alice <Admin>",
    items: [{ sku: "gpu-1", qty: 2, unitPrice: 100 }],
  },
  null,
  2,
);

function RenderedBlock({
  title,
  content,
  format,
}: {
  title: string;
  content: string;
  format: string;
}) {
  const [copied, setCopied] = useState(false);
  const [previewHtml, setPreviewHtml] = useState(false);

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(content);
      setCopied(true);
      setTimeout(() => setCopied(false), 1200);
    } catch {
      // Clipboard may be restricted in non-HTTPS contexts
    }
  }

  return (
    <div className="flex flex-col gap-1.5 rounded-lg border border-slate-200 bg-slate-50 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-mono text-xs font-semibold text-slate-800">
          {title}
        </span>
        <div className="flex items-center gap-1.5">
          {format === "html" && (
            <button
              type="button"
              onClick={() => setPreviewHtml((p) => !p)}
              className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
            >
              {previewHtml ? (
                <>
                  <Code2 className="h-3 w-3" />
                  Source
                </>
              ) : (
                <>
                  <Eye className="h-3 w-3" />
                  Safe Preview
                </>
              )}
            </button>
          )}
          <button
            type="button"
            onClick={() => void handleCopy()}
            className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
          >
            {copied ? (
              <Check className="h-3 w-3 text-emerald-600" />
            ) : (
              <Copy className="h-3 w-3" />
            )}
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
      </div>
      {format === "html" && previewHtml ? (
        <iframe
          sandbox=""
          srcDoc={content}
          title={title}
          className="h-44 w-full rounded-lg border border-slate-200 bg-white"
        />
      ) : (
        <pre className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-slate-900 p-3 font-mono text-xs leading-relaxed text-slate-100">
          {content}
        </pre>
      )}
    </div>
  );
}

export function TemplateView({ workspace }: TemplateViewProps) {
  const candidates = useMemo(() => {
    const matchingDefs = workspace.definitions.filter(isTemplateDefinition);
    return matchingDefs.length > 0 ? matchingDefs : workspace.definitions;
  }, [workspace.definitions]);

  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [inputText, setInputText] = useState(DEFAULT_INPUT);
  const [result, setResult] = useState<TemplateRenderResponse | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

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

  async function runRender() {
    setError("");
    let parsedInput: unknown;
    try {
      parsedInput = JSON.parse(inputText);
    } catch (err) {
      setError(
        `Invalid JSON input: ${err instanceof Error ? err.message : String(err)}`,
      );
      return;
    }

    setLoading(true);
    try {
      const res = await apiRequest<TemplateRenderResponse>(
        "/api/v1/templates/render",
        {
          method: "POST",
          body: JSON.stringify({
            root,
            scope,
            overlayKeys: selectedOverlays,
            input: parsedInput,
          }),
        },
      );
      setResult(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  const partEntries = Object.entries(result?.parts ?? {}).sort(([a], [b]) =>
    a.localeCompare(b),
  );

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-bold text-slate-900">
          Template Render Playground
        </h1>
        <p className="text-sm text-slate-500">
          Render versioned single-body or multi-part templates with slot and
          parameter overlays, inspecting escaped output alongside slot and
          parameter provenance.
        </p>
      </div>

      <ErrorBanner kind="error" message={error} />

      <div className="grid grid-cols-1 gap-4 rounded-xl border border-slate-200 bg-white p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-semibold text-slate-600">
            Template Definition
          </span>
          <select
            id="template-root"
            name="templateRoot"
            value={root}
            onChange={(e) => setRoot(e.target.value)}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 font-mono text-sm"
          >
            {candidates.map((d) => (
              <option key={d.ref} value={d.ref}>
                {d.ref}
                {isTemplateDefinition(d) ? "" : " (non-template)"}
              </option>
            ))}
          </select>
        </label>

        <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

        <button
          type="button"
          disabled={!root || loading}
          onClick={() => void runRender()}
          className="mt-5 inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800 disabled:opacity-50"
        >
          <Play className="h-4 w-4" />
          {loading ? "Rendering..." : "Render"}
        </button>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4">
          <h2 className="text-sm font-semibold text-slate-900">
            Runtime JSON Input
          </h2>
          <textarea
            id="template-input"
            name="templateInput"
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
              Click <strong>Render</strong> to inspect rendered output, slot
              provenance, and parameter provenance.
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-slate-900">
                  Rendered Output
                </h2>
                <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono text-xs font-semibold text-slate-700">
                  format: {result.format}
                </span>
              </div>

              {result.rendered !== undefined && (
                <RenderedBlock
                  title="body"
                  content={result.rendered}
                  format={result.format}
                />
              )}

              {partEntries.map(([name, content]) => (
                <RenderedBlock
                  key={name}
                  title={`parts.${name}`}
                  content={content}
                  format={result.format}
                />
              ))}

              <ProvenanceList
                title="Slot Provenance"
                provenance={result.slotProvenance}
              />

              <ProvenanceList
                title="Parameter Provenance Used in Template"
                provenance={result.parameterProvenance}
              />
            </>
          )}
        </div>
      </div>
    </div>
  );
}
