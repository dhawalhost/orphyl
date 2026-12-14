import { useEffect, useState } from "react";
import { RotateCcw, Save, ShieldCheck } from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { SchemaFormField } from "@/components/SchemaFormField";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  apiRequest,
  collectValuesWildcard,
  defaultForSchema,
  deleteAtTokens,
  parsePointer,
  setAtTokens,
} from "@/lib/api";
import type {
  DefinitionAuthorResponse,
  Kind,
  WorkspaceResponse,
} from "@/types/api";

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
  const isUnversioned = selectedKind?.spec.versioning === "unversioned";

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
      ...(isUnversioned ? {} : { version: version.trim() }),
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
    <div className="space-y-6">
      <PageHeader
        eyebrow="Workspace · Authoring"
        headingAs="h1"
        title="Schema-Driven Definition Author"
        description="Generate canonical Definition JSON from Kind schemas, typed reference pickers, and live constraint indicators."
      />

      <Card>
        <CardContent className="grid grid-cols-1 gap-3.5 p-5 sm:grid-cols-4 sm:items-end">
          <div className="space-y-1.5">
            <Label htmlFor="author-kind">Kind @ Version</Label>
            <NativeSelect
              id="author-kind"
              name="authorKind"
              value={kindKey}
              onChange={(e) => setKindKey(e.target.value)}
              className="font-mono"
            >
              {workspace.kinds.map((k) => {
                const key = `${k.metadata.id}@${k.metadata.version}`;
                return (
                  <option key={key} value={key}>
                    {key}
                  </option>
                );
              })}
            </NativeSelect>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="author-id">Definition ID</Label>
            <Input
              id="author-id"
              name="authorId"
              type="text"
              value={defID}
              onChange={(e) => setDefID(e.target.value)}
              placeholder="no whitespace, / or @"
              className="font-mono"
            />
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="author-version">Snapshot Version</Label>
              {isUnversioned && <Badge variant="mono">unversioned</Badge>}
            </div>
            <Input
              id="author-version"
              name="authorVersion"
              type="text"
              value={isUnversioned ? "" : version}
              onChange={(e) => setVersion(e.target.value)}
              placeholder={isUnversioned ? "omitted (in-place updates)" : "e.g. 1.0.0"}
              disabled={isUnversioned}
              className="font-mono"
            />
          </div>

          <div className="flex h-9 items-center justify-between rounded-lg border border-input bg-surface-subtle px-3 text-xs font-medium text-foreground">
            <span>Raw JSON spec mode</span>
            <Switch
              id="author-raw-mode"
              checked={rawMode}
              onCheckedChange={(next) => {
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
              aria-label="Raw JSON spec mode"
            />
          </div>
        </CardContent>
      </Card>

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
                <Badge key={idx} variant={ok ? "success" : "warning"} className="font-mono">
                  sum-equals {c.path}: {sum} / {String(c.target)}
                </Badge>
              );
            }
            if (c.type === "unique-by") {
              const vals = collectValuesWildcard(spec, parsePointer(c.path));
              const ok = new Set(vals.map((v) => JSON.stringify(v))).size === vals.length;
              return (
                <Badge key={idx} variant={ok ? "success" : "warning"} className="font-mono">
                  unique-by {c.path}
                </Badge>
              );
            }
            return (
              <Badge key={idx} variant="mono">
                {c.type} {c.path} → {c.ref_path}
                {c.target_path}
              </Badge>
            );
          })}
        </div>
      )}

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <Card>
          <CardHeader className="items-center">
            <CardTitle>Spec Fields</CardTitle>
            <Button type="button" variant="outline" size="xs" onClick={() => resetSpecToKind(selectedKind)}>
              <RotateCcw className="h-3.5 w-3.5" /> Reset Defaults
            </Button>
          </CardHeader>
          <CardContent>
            {!selectedKind ? (
              <p className="text-xs text-muted-foreground">No Kinds registered.</p>
            ) : rawMode ? (
              <Textarea
                id="author-spec-json"
                name="authorSpecJson"
                mono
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
          </CardContent>
        </Card>

        <Card className="h-fit">
          <CardContent className="flex flex-col gap-4 p-5">
            <JsonCodeBox
              title="Canonical Definition Envelope"
              value={envelope}
              downloadName={`${defID || "definition"}_v${version || "1.0.0"}.json`}
            />
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" onClick={() => void submit(true)}>
                <ShieldCheck className="h-4 w-4" /> Dry-Run Validate
              </Button>
              <Button type="button" onClick={() => void submit(false)}>
                <Save className="h-4 w-4" /> Save Immutable Snapshot
              </Button>
            </div>
            {banner && <ErrorBanner kind={banner.kind} message={banner.message} />}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
