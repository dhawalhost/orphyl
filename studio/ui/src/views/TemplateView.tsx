import { useEffect, useMemo, useState } from "react";
import { Check, Code2, Copy, Eye, FileText, Play } from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { OverlayPicker } from "@/components/OverlayPicker";
import { ProvenanceList } from "@/components/ProvenanceList";
import { ScopeEditor } from "@/components/ScopeEditor";
import { EmptyState } from "@/components/layout/EmptyState";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Textarea } from "@/components/ui/textarea";
import { apiRequest } from "@/lib/api";
import type {
  DefinitionItem,
  Scope,
  TemplateRenderResponse,
  WorkspaceResponse,
} from "@/types/api";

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
    <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface-subtle p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-mono text-xs font-semibold text-foreground">
          {title}
        </span>
        <div className="flex items-center gap-1.5">
          {format === "html" && (
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={() => setPreviewHtml((p) => !p)}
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
            </Button>
          )}
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={() => void handleCopy()}
          >
            {copied ? (
              <Check className="h-3 w-3 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <Copy className="h-3 w-3" />
            )}
            {copied ? "Copied" : "Copy"}
          </Button>
        </div>
      </div>
      {format === "html" && previewHtml ? (
        <iframe
          sandbox=""
          srcDoc={content}
          title={title}
          className="h-44 w-full rounded-lg border border-border bg-white"
        />
      ) : (
        <pre className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-code-bg p-3 font-mono text-xs leading-relaxed text-code-fg">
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
    <div className="flex flex-col gap-5">
      <PageHeader
        headingAs="h1"
        title="Template Render Playground"
        description="Render versioned single-body or multi-part templates with slot and parameter overlays, inspecting escaped output alongside slot and parameter provenance."
      />

      <ErrorBanner kind="error" message={error} />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="template-root">Template Definition</Label>
            <NativeSelect
              id="template-root"
              name="templateRoot"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
              className="font-mono"
            >
              {candidates.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref}
                  {isTemplateDefinition(d) ? "" : " (non-template)"}
                </option>
              ))}
            </NativeSelect>
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

          <Button
            type="button"
            disabled={!root || loading}
            onClick={() => void runRender()}
            className="lg:mt-5"
          >
            <Play className="h-4 w-4" />
            {loading ? "Rendering..." : "Render"}
          </Button>
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm">Runtime JSON Input</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <Textarea
              id="template-input"
              name="templateInput"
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
                icon={<FileText className="h-5 w-5" />}
                title="No template rendered yet"
                description="Click Render to inspect rendered output, slot provenance, and parameter provenance."
              />
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-foreground">
                    Rendered Output
                  </h2>
                  <Badge variant="mono">format: {result.format}</Badge>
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
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
