import { useState } from "react";
import { BookOpen } from "lucide-react";
import { JsonCodeBox } from "@/components/JsonCodeBox";
import { EmptyState } from "@/components/layout/EmptyState";
import { PageHeader } from "@/components/layout/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import type { WorkspaceResponse } from "@/types/api";

interface KindsViewProps {
  workspace: WorkspaceResponse;
}

export function KindsView({ workspace }: KindsViewProps) {
  const [query, setQuery] = useState("");
  const filtered = workspace.kinds.filter((k) =>
    `${k.metadata.id}@${k.metadata.version}`
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  );

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow="Workspace · Schema Registry"
        headingAs="h1"
        title="Registered Kinds Catalog"
        description="Draft 2020-12 JSON Schemas, typed reference rules, override policies, and semantic constraints."
        actions={
          <Input
            id="kinds-search"
            name="kindsSearch"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter kinds (e.g. traffic_policy)"
            className="w-64"
          />
        }
      />

      {filtered.length === 0 ? (
        <EmptyState
          icon={<BookOpen className="h-5 w-5" />}
          title="No matching Kinds"
          description="Try clearing the search query or load a pack containing Kind schemas."
        />
      ) : (
        <div className="flex flex-col gap-4">
          {filtered.map((k) => {
            const refStr = `${k.metadata.id}@${k.metadata.version}`;
            return (
              <Card key={refStr}>
                <CardHeader className="items-center">
                  <h2 className="font-mono text-sm font-bold text-foreground">{refStr}</h2>
                  <div className="flex flex-wrap gap-1.5">
                    <Badge variant="default">refs: {k.spec.references?.length ?? 0}</Badge>
                    <Badge variant="brand">overrides: {k.spec.overrides?.length ?? 0}</Badge>
                    <Badge variant="success">constraints: {k.spec.constraints?.length ?? 0}</Badge>
                  </div>
                </CardHeader>
                <CardContent>
                  <JsonCodeBox title="Kind Spec" value={k.spec} maxHeightClass="max-h-80" />
                </CardContent>
              </Card>
            );
          })}
        </div>
      )}
    </div>
  );
}
