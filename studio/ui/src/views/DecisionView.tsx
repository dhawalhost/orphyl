import { useEffect, useMemo, useState } from "react";
import { CheckCircle2, Play, Scale, XCircle } from "lucide-react";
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
import { cn } from "@/lib/utils";
import type {
  DecisionEvaluateResponse,
  DefinitionItem,
  Scope,
  WorkspaceResponse,
} from "@/types/api";

interface DecisionViewProps {
  workspace: WorkspaceResponse;
}

export function isDecisionDefinition(d: DefinitionItem): boolean {
  if (d.kind === "decision_table") return true;
  const spec = d.definition.spec;
  return (
    typeof spec === "object" &&
    spec !== null &&
    Array.isArray(spec.rules) &&
    typeof spec.hitPolicy === "string"
  );
}

export function DecisionView({ workspace }: DecisionViewProps) {
  const candidates = useMemo(() => {
    const decisionDefs = workspace.definitions.filter(isDecisionDefinition);
    return decisionDefs.length > 0 ? decisionDefs : workspace.definitions;
  }, [workspace.definitions]);

  const [root, setRoot] = useState(candidates[0]?.ref ?? "");
  const [scope, setScope] = useState<Scope>({});
  const [selectedOverlays, setSelectedOverlays] = useState<string[]>([]);
  const [inputText, setInputText] = useState(
    JSON.stringify(
      {
        amount: 2500,
        risk_score: 40,
        region: "us",
        verified: true,
      },
      null,
      2,
    ),
  );
  const [result, setResult] = useState<DecisionEvaluateResponse | null>(null);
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

  async function runEvaluate() {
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
      const res = await apiRequest<DecisionEvaluateResponse>(
        "/api/v1/decisions/evaluate",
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
        title="Decision Playground"
        description="Evaluate resolved decision tables against runtime JSON inputs and inspect rule traces linked directly back to Orphyl parameter provenance."
      />

      <ErrorBanner kind="error" message={error} />

      <Card>
        <CardContent className="grid grid-cols-1 gap-4 p-4 lg:grid-cols-[1.2fr_1.4fr_auto] lg:items-start">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="decision-root">Decision Table Definition</Label>
            <NativeSelect
              id="decision-root"
              name="decisionRoot"
              value={root}
              onChange={(e) => setRoot(e.target.value)}
              className="font-mono"
            >
              {candidates.map((d) => (
                <option key={d.ref} value={d.ref}>
                  {d.ref}
                  {isDecisionDefinition(d) ? "" : " (non-table)"}
                </option>
              ))}
            </NativeSelect>
          </div>

          <ScopeEditor scope={scope} onChange={setScope} defaultKey="tenant" />

          <Button
            type="button"
            disabled={!root || loading}
            onClick={() => void runEvaluate()}
            className="lg:mt-5"
          >
            <Play className="h-4 w-4" />
            {loading ? "Evaluating..." : "Evaluate"}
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
              id="decision-input"
              name="decisionInput"
              rows={10}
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
                icon={<Scale className="h-5 w-5" />}
                title="No decision evaluated yet"
                description="Click Evaluate to inspect decision outcome, parameter provenance, and rule trace."
              />
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-foreground">
                    Decision Outcome
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    <Badge variant="mono">hitPolicy: {result.hitPolicy}</Badge>
                    {result.usedDefault ? (
                      <Badge variant="warning">defaultOutput</Badge>
                    ) : result.matched ? (
                      <Badge variant="success">
                        matched: {result.matchedRuleIds.join(", ")}
                      </Badge>
                    ) : (
                      <Badge variant="outline">no match</Badge>
                    )}
                  </div>
                </div>

                <JsonCodeBox
                  title={result.hitPolicy === "collect" ? "Outputs" : "Output"}
                  value={
                    result.hitPolicy === "collect"
                      ? result.outputs ?? []
                      : result.output ?? null
                  }
                  maxHeightClass="max-h-56"
                />

                <ProvenanceList
                  title="Parameter Provenance Used in Decision"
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
            <CardTitle className="text-sm">Rule Evaluation Trace</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            {result.trace.map((rt) => (
              <div
                key={rt.ruleId}
                className={cn(
                  "rounded-lg border p-3",
                  rt.matched
                    ? "border-emerald-500/30 bg-emerald-500/5"
                    : "border-border bg-surface-subtle"
                )}
              >
                <div className="mb-2 flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    {rt.matched ? (
                      <CheckCircle2 className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                    ) : (
                      <XCircle className="h-4 w-4 text-muted-foreground" />
                    )}
                    <code className="text-xs font-bold text-foreground">
                      {rt.ruleId}
                    </code>
                  </div>
                  <Badge variant={rt.matched ? "success" : "outline"}>
                    {rt.matched ? "MATCHED" : "SKIPPED / FALSE"}
                  </Badge>
                </div>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="h-8 py-1 pr-2 text-[11px]">
                        Field
                      </TableHead>
                      <TableHead className="h-8 py-1 pr-2 text-[11px]">
                        Op
                      </TableHead>
                      <TableHead className="h-8 py-1 pr-2 text-[11px]">
                        Actual
                      </TableHead>
                      <TableHead className="h-8 py-1 pr-2 text-[11px]">
                        Expected
                      </TableHead>
                      <TableHead className="h-8 py-1 pr-2 text-[11px]">
                        Source
                      </TableHead>
                      <TableHead className="h-8 py-1 text-[11px]">
                        Result
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rt.conditions.map((c, idx) => (
                      <TableRow key={idx} className="font-mono text-xs">
                        <TableCell className="py-1.5 pr-2">{c.field}</TableCell>
                        <TableCell className="py-1.5 pr-2">{c.op}</TableCell>
                        <TableCell className="py-1.5 pr-2">
                          {c.missing ? "(missing)" : JSON.stringify(c.actual)}
                        </TableCell>
                        <TableCell className="py-1.5 pr-2">
                          {c.expected !== undefined
                            ? JSON.stringify(c.expected)
                            : "-"}
                        </TableCell>
                        <TableCell className="py-1.5 pr-2 font-sans">
                          {c.paramSource ? (
                            <Badge
                              variant={
                                c.paramSource.source === "overlay"
                                  ? "brand"
                                  : "outline"
                              }
                            >
                              {c.paramPath}: {c.paramSource.source}
                            </Badge>
                          ) : (
                            <span className="text-muted-foreground">literal</span>
                          )}
                        </TableCell>
                        <TableCell className="py-1.5 font-sans">
                          <Badge variant={c.passed ? "success" : "destructive"}>
                            {c.passed ? "PASS" : "FAIL"}
                          </Badge>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            ))}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
