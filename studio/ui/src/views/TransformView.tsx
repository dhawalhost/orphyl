import { useEffect, useMemo, useState } from "react";
import { CheckCircle2, Play, Repeat, SkipForward } from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { apiRequest } from "@/lib/api";
import type {
  DefinitionItem,
  Scope,
  TransformExecuteResponse,
  WorkspaceResponse,
} from "@/types/api";

interface TransformViewProps {
  workspace: WorkspaceResponse;
}

export function isTransformDefinition(d: DefinitionItem): boolean {
  if (d.kind === "transform_pipeline") return true;
  const spec = d.definition.spec;
  if (typeof spec !== "object" || spec === null || !Array.isArray(spec.steps)) {
    return false;
  }
  const first = spec.steps[0] as Record<string, unknown> | undefined;
  return Boolean(
    first && typeof first.op === "string" && typeof first.type !== "string",
  );
}

const DEFAULT_INPUT = JSON.stringify(
  {
    order: { id: "ord-901" },
    customer: { email: "  ALICE@Example.com " },
    items: [
      { sku: "gpu-1", qty: 2, unitPrice: 100 },
      { sku: "freebie", qty: 0, unitPrice: 0 },
    ],
  },
  null,
  2,
);

export function TransformView({ workspace }: TransformViewProps) {
  const candidates = useMemo(() => {
    const matchingDefs = workspace.definitions.filter(isTransformDefinition);
    return matchingDefs.length > 0 ? matchingDefs : workspace.definitions;
  }, [workspace.definitions]);

  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [inputText, setInputText] = useState(DEFAULT_INPUT);
  const [result, setResult] = useState<TransformExecuteResponse | null>(null);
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

  async function runExecute() {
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
      const res = await apiRequest<TransformExecuteResponse>(
        "/api/v1/transforms/execute",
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

  return (
    <div className="flex flex-col gap-5">
      <PageHeader
        headingAs="h1"
        title="Transform Pipeline Playground"
        description="Execute declarative JSON-to-JSON transform pipelines against runtime inputs and inspect per-step execution traces and parameter provenance."
      />

      <ErrorBanner kind="error" message={error} />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="transform-root">Transform Pipeline Definition</Label>
            <NativeSelect
              id="transform-root"
              name="transformRoot"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
              className="font-mono"
            >
              {candidates.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref}
                  {isTransformDefinition(d) ? "" : " (non-pipeline)"}
                </option>
              ))}
            </NativeSelect>
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="region" />

          <Button
            type="button"
            disabled={!root || loading}
            onClick={() => void runExecute()}
            className="lg:mt-5"
          >
            <Play className="h-4 w-4" />
            {loading ? "Executing..." : "Execute"}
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
              id="transform-input"
              name="transformInput"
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
                icon={<Repeat className="h-5 w-5" />}
                title="No transform executed yet"
                description="Click Execute to inspect transformed JSON output, parameter provenance, and step execution trace."
              />
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-foreground">
                    Transform Outcome
                  </h2>
                  <Badge variant="mono">mode: {result.mode}</Badge>
                </div>

                <JsonCodeBox
                  title="Output"
                  value={result.output ?? {}}
                  downloadName="transform-output.json"
                  maxHeightClass="max-h-72"
                />

                <ProvenanceList
                  title="Parameter Provenance Used in Transform"
                  provenance={result.parameterProvenance}
                />
              </>
            )}
          </CardContent>
        </Card>
      </div>

      {result && (
        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm">
              Step Execution Trace ({result.trace.length})
            </CardTitle>
          </CardHeader>
          <CardContent>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 py-1.5 pr-3 text-[11px]">
                    Step ID
                  </TableHead>
                  <TableHead className="h-8 py-1.5 pr-3 text-[11px]">
                    Op
                  </TableHead>
                  <TableHead className="h-8 py-1.5 pr-3 text-[11px]">
                    Target
                  </TableHead>
                  <TableHead className="h-8 py-1.5 pr-3 text-[11px]">
                    Items
                  </TableHead>
                  <TableHead className="h-8 py-1.5 pr-3 text-[11px]">
                    Params
                  </TableHead>
                  <TableHead className="h-8 py-1.5 text-[11px]">
                    Status
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {result.trace.map((st) => (
                  <TableRow key={st.stepId} className="font-mono text-xs">
                    <TableCell className="py-2 pr-3 font-semibold text-foreground">
                      {st.stepId}
                    </TableCell>
                    <TableCell className="py-2 pr-3 font-sans">
                      <Badge variant="mono">{st.op}</Badge>
                    </TableCell>
                    <TableCell className="py-2 pr-3 text-muted-foreground">
                      {st.target || "/"}
                    </TableCell>
                    <TableCell className="py-2 pr-3 text-muted-foreground">
                      {st.itemsIn !== undefined || st.itemsOut !== undefined
                        ? `${st.itemsIn ?? 0} → ${st.itemsOut ?? 0}`
                        : "-"}
                    </TableCell>
                    <TableCell className="py-2 pr-3 text-muted-foreground">
                      {st.paramPaths && st.paramPaths.length > 0
                        ? st.paramPaths.join(", ")
                        : "-"}
                    </TableCell>
                    <TableCell className="py-2 font-sans">
                      {st.skipped ? (
                        <Badge variant="outline" className="gap-1">
                          <SkipForward className="h-3 w-3" />
                          SKIPPED
                        </Badge>
                      ) : st.applied ? (
                        <Badge variant="success" className="gap-1">
                          <CheckCircle2 className="h-3 w-3" />
                          APPLIED
                        </Badge>
                      ) : (
                        <Badge variant="outline">NO-OP</Badge>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
