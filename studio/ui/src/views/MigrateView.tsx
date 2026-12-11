import { useEffect, useState } from "react";
import { ArrowRight, CheckCircle2, ShieldAlert } from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { apiRequest, formatEngineError } from "@/lib/api";
import type { MigrationRunResponse, WorkspaceResponse } from "@/types/api";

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
    <div className="space-y-6">
      <PageHeader
        eyebrow="Workspace · Schema Upgrades"
        headingAs="h1"
        title="Explicit Version Migrations"
        description="Upgrade Definitions declaratively across Kind versions, check overlay compatibility, and audit downstream pinned references."
      />

      {banner && <ErrorBanner kind={banner.kind} message={banner.message} />}

      <Card>
        <CardContent className="grid grid-cols-1 gap-3.5 p-5 sm:grid-cols-4">
          <div className="space-y-1.5">
            <Label htmlFor="migrate-migration">Migration Artifact</Label>
            <NativeSelect
              id="migrate-migration"
              name="migrateMigration"
              value={migKey}
              onChange={(e) => setMigKey(e.target.value)}
              className="font-mono"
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
            </NativeSelect>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="migrate-target">Source Definition</Label>
            <NativeSelect
              id="migrate-target"
              name="migrateTarget"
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
            <Label htmlFor="migrate-new-version">New Definition Version</Label>
            <Input
              id="migrate-new-version"
              name="migrateNewVersion"
              type="text"
              value={newVersion}
              onChange={(e) => setNewVersion(e.target.value)}
              className="font-mono"
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="migrate-overlay-version">New Overlay Version (optional)</Label>
            <Input
              id="migrate-overlay-version"
              name="migrateOverlayVersion"
              type="text"
              value={newOverlayVersion}
              onChange={(e) => setNewOverlayVersion(e.target.value)}
              placeholder="defaults to new version"
              className="font-mono"
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Overlays Targeting {targetRef}</CardTitle>
        </CardHeader>
        <CardContent>
          {matchingOverlays.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              No workspace overlays target this Definition.
            </p>
          ) : (
            <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2 lg:grid-cols-3">
              {matchingOverlays.map((o, idx) => (
                <label
                  key={o.key}
                  className="flex cursor-pointer items-center gap-2.5 rounded-lg border border-border bg-surface-subtle p-3 hover:bg-surface-hover"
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
                    className="h-4 w-4 accent-primary"
                  />
                  <code className="text-xs text-foreground">{o.key}</code>
                </label>
              ))}
            </div>
          )}
        </CardContent>
        <CardFooter className="justify-start">
          <Button
            type="button"
            variant="outline"
            disabled={!migKey}
            onClick={() => void runMigration(false)}
          >
            Dry-Run Migration
          </Button>
          <Button
            type="button"
            disabled={!result?.compatible}
            onClick={() => void runMigration(true)}
          >
            Apply Migration <ArrowRight className="h-3.5 w-3.5" />
          </Button>
        </CardFooter>
      </Card>

      {result && (
        <div className="space-y-5">
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
            <Card>
              <CardContent className="p-5">
                <JsonCodeBox
                  title="Migrated Definition Snapshot"
                  value={result.definition}
                  downloadName={`${result.definition.metadata.id}_v${result.definition.metadata.version}.json`}
                />
              </CardContent>
            </Card>

            <Card className="overflow-hidden">
              <CardHeader>
                <CardTitle>Field Changes</CardTitle>
              </CardHeader>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Pointer</TableHead>
                    <TableHead>Op</TableHead>
                    <TableHead>Before</TableHead>
                    <TableHead>After</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {result.fieldChanges.map((fc) => (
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
          </div>

          <Card className="overflow-hidden">
            <CardHeader className="items-center">
              <CardTitle>Overlay Retargeting &amp; Compatibility</CardTitle>
              <Badge variant={result.compatible ? "success" : "destructive"}>
                {result.compatible ? (
                  <CheckCircle2 className="h-3.5 w-3.5" />
                ) : (
                  <ShieldAlert className="h-3.5 w-3.5" />
                )}
                {result.compatible ? "All Checked Overlays Compatible" : "Blocked Overlay Detected"}
              </Badge>
            </CardHeader>
            {result.overlays.length === 0 ? (
              <CardContent>
                <p className="text-xs text-muted-foreground">No overlays checked.</p>
              </CardContent>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Source Overlay</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Detail / Error</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {result.overlays.map((o) => (
                    <TableRow key={o.sourceOverlay}>
                      <TableCell className="font-mono">{o.sourceOverlay}</TableCell>
                      <TableCell>
                        <Badge variant={o.compatible ? "success" : "destructive"}>
                          {o.compatible ? "PASS" : "BLOCKED"}
                        </Badge>
                      </TableCell>
                      <TableCell className="font-mono text-muted-foreground">
                        {o.compatible && o.migratedOverlay
                          ? `${o.migratedOverlay.metadata.id}@${o.migratedOverlay.metadata.version}`
                          : formatEngineError(o.error)}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </Card>

          <Card className="overflow-hidden">
            <CardHeader>
              <CardTitle>Downstream Dependents Still Pinning Source</CardTitle>
            </CardHeader>
            {result.dependents.length === 0 ? (
              <CardContent>
                <p className="text-xs text-muted-foreground">
                  No downstream snapshots reference {targetRef}.
                </p>
              </CardContent>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Dependent</TableHead>
                    <TableHead>Path</TableHead>
                    <TableHead>Current Pinned Ref</TableHead>
                    <TableHead>Suggested New Ref</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {result.dependents.map((d, idx) => (
                    <TableRow key={idx} className="font-mono">
                      <TableCell>
                        {d.definition.kind}/{d.definition.id}@{d.definition.version}
                      </TableCell>
                      <TableCell>{d.path}</TableCell>
                      <TableCell className="text-muted-foreground">{d.currentRef.version}</TableCell>
                      <TableCell className="text-accent-text">{d.newRef.version}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </Card>
        </div>
      )}
    </div>
  );
}
