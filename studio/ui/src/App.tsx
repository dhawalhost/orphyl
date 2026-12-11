import { useCallback, useEffect, useState } from "react";
import {
  ArrowLeftRight,
  BookOpen,
  FileCode2,
  FilePlus2,
  GitBranch,
  Layers,
  LayoutTemplate,
  Moon,
  RefreshCw,
  Scale,
  SlidersHorizontal,
  Sun,
  Workflow,
} from "lucide-react";
import { ErrorBanner } from "@/components/ErrorBanner";
import { OrphylLogo } from "@/components/OrphylLogo";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { apiRequest } from "@/lib/api";
import { useTheme } from "@/lib/theme";
import { cn } from "@/lib/utils";
import type { DefinitionItem, WorkspaceResponse } from "@/types/api";
import { AuthorView } from "@/views/AuthorView";
import { DecisionView, isDecisionDefinition } from "@/views/DecisionView";
import { KindsView } from "@/views/KindsView";
import { MigrateView } from "@/views/MigrateView";
import { OverlayView } from "@/views/OverlayView";
import { ResolveView } from "@/views/ResolveView";
import { TemplateView, isTemplateDefinition } from "@/views/TemplateView";
import { TransformView, isTransformDefinition } from "@/views/TransformView";
import { UIView, isUIDefinition } from "@/views/UIView";
import { WorkflowView, isWorkflowDefinition } from "@/views/WorkflowView";

type TabID =
  | "resolve"
  | "author"
  | "overlay"
  | "migrate"
  | "kinds"
  | "decision"
  | "transform"
  | "template"
  | "workflow"
  | "ui";

const WORKSPACE_NAV: Array<{ id: TabID; label: string; Icon: typeof GitBranch }> = [
  { id: "resolve", label: "Graph & Resolve", Icon: GitBranch },
  { id: "author", label: "Author Definition", Icon: FilePlus2 },
  { id: "overlay", label: "Overlay Builder", Icon: SlidersHorizontal },
  { id: "migrate", label: "Migrations", Icon: Layers },
  { id: "kinds", label: "Kinds Catalog", Icon: BookOpen },
];

const PLAYGROUND_NAV: Array<{
  id: TabID;
  label: string;
  Icon: typeof Scale;
  match: (d: DefinitionItem) => boolean;
}> = [
  { id: "decision", label: "Decisions", Icon: Scale, match: isDecisionDefinition },
  {
    id: "transform",
    label: "Transforms",
    Icon: ArrowLeftRight,
    match: isTransformDefinition,
  },
  { id: "template", label: "Templates", Icon: FileCode2, match: isTemplateDefinition },
  { id: "workflow", label: "Workflows", Icon: Workflow, match: isWorkflowDefinition },
  { id: "ui", label: "Dynamic UI", Icon: LayoutTemplate, match: isUIDefinition },
];

export default function App() {
  const { theme, toggleTheme } = useTheme();
  const [tab, setTab] = useState<TabID>("resolve");
  const [workspace, setWorkspace] = useState<WorkspaceResponse | null>(null);
  const [loadError, setLoadError] = useState("");
  const [refreshing, setRefreshing] = useState(false);

  const loadWorkspace = useCallback(async () => {
    setLoadError("");
    setRefreshing(true);
    try {
      const ws = await apiRequest<WorkspaceResponse>("/api/v1/workspace");
      setWorkspace(ws);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    } finally {
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void loadWorkspace();
  }, [loadWorkspace]);

  const activeLabel =
    [...WORKSPACE_NAV, ...PLAYGROUND_NAV].find((n) => n.id === tab)?.label ?? "Graph & Resolve";

  return (
    <div className="flex min-h-screen flex-col bg-background text-foreground md:flex-row">
      {/* Left Studio Sidebar */}
      <aside className="flex shrink-0 flex-col border-b border-border bg-card md:sticky md:top-0 md:h-screen md:w-64 md:border-b-0 md:border-r">
        <div className="flex h-14 items-center justify-between border-b border-border px-4">
          <div className="flex items-center gap-2.5">
            <OrphylLogo variant="horizontal" theme={theme} height={22} title="Orphyl" />
            <Badge variant="outline" className="rounded-md px-1.5 py-0.5 text-[10px] uppercase tracking-[0.16em]">
              Studio
            </Badge>
          </div>
        </div>

        <nav
          className="flex flex-1 flex-row gap-2 overflow-x-auto p-3 md:flex-col md:gap-4 md:overflow-y-auto"
          aria-label="Studio navigation"
        >
          <div className="flex gap-1 md:flex-col md:gap-0.5">
            <div className="hidden px-2.5 pb-1 text-[10px] font-semibold uppercase tracking-[0.16em] text-muted-foreground md:block">
              Workspace
            </div>
            {WORKSPACE_NAV.map(({ id, label, Icon }) => {
              const active = tab === id;
              return (
                <button
                  key={id}
                  type="button"
                  onClick={() => setTab(id)}
                  className={cn(
                    "relative flex h-8 items-center gap-2.5 whitespace-nowrap rounded-lg px-2.5 text-left text-xs transition-colors cursor-pointer",
                    active
                      ? "bg-primary/12 font-semibold text-foreground before:absolute before:inset-y-1.5 before:left-0 before:w-0.5 before:rounded-full before:bg-primary"
                      : "font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                  )}
                >
                  <Icon className={cn("h-4 w-4 shrink-0", active && "text-accent-text")} />
                  <span>{label}</span>
                </button>
              );
            })}
          </div>

          <div className="flex gap-1 md:flex-col md:gap-0.5">
            <div className="hidden px-2.5 pb-1 text-[10px] font-semibold uppercase tracking-[0.16em] text-muted-foreground md:block">
              Playgrounds
            </div>
            {PLAYGROUND_NAV.map(({ id, label, Icon, match }) => {
              const active = tab === id;
              const count = workspace ? workspace.definitions.filter(match).length : 0;
              return (
                <button
                  key={id}
                  type="button"
                  onClick={() => setTab(id)}
                  className={cn(
                    "relative flex h-8 items-center justify-between gap-2 whitespace-nowrap rounded-lg px-2.5 text-left text-xs transition-colors cursor-pointer",
                    active
                      ? "bg-primary/12 font-semibold text-foreground before:absolute before:inset-y-1.5 before:left-0 before:w-0.5 before:rounded-full before:bg-primary"
                      : "font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                  )}
                >
                  <span className="flex items-center gap-2.5">
                    <Icon className={cn("h-4 w-4 shrink-0", active && "text-accent-text")} />
                    <span>{label}</span>
                  </span>
                  {count > 0 && (
                    <Badge variant={active ? "brand" : "mono"} className="px-1.5 py-0 text-[10px]">
                      {count}
                    </Badge>
                  )}
                </button>
              );
            })}
          </div>
        </nav>

        {/* Workspace Stats + Theme Toggle */}
        <div className="space-y-2.5 border-t border-border p-3">
          {workspace && (
            <div className="grid grid-cols-2 gap-1.5">
              <div className="rounded-lg border border-border bg-surface-subtle px-2.5 py-1.5 text-[11px]">
                <div className="font-mono font-semibold tabular-nums text-foreground">{workspace.kinds.length}</div>
                <div className="text-muted-foreground">Kinds</div>
              </div>
              <div className="rounded-lg border border-border bg-surface-subtle px-2.5 py-1.5 text-[11px]">
                <div className="font-mono font-semibold tabular-nums text-foreground">{workspace.definitions.length}</div>
                <div className="text-muted-foreground">Definitions</div>
              </div>
              <div className="rounded-lg border border-border bg-surface-subtle px-2.5 py-1.5 text-[11px]">
                <div className="font-mono font-semibold tabular-nums text-foreground">{workspace.overlays.length}</div>
                <div className="text-muted-foreground">Overlays</div>
              </div>
              <div className="rounded-lg border border-border bg-surface-subtle px-2.5 py-1.5 text-[11px]">
                <div className="font-mono font-semibold tabular-nums text-foreground">{workspace.migrations.length}</div>
                <div className="text-muted-foreground">Migrations</div>
              </div>
            </div>
          )}

          <Button
            type="button"
            variant="outline"
            size="xs"
            aria-label="Toggle color theme"
            onClick={toggleTheme}
            className="w-full justify-start"
          >
            {theme === "light" ? <Moon className="h-3.5 w-3.5" /> : <Sun className="h-3.5 w-3.5" />}
            <span>{theme === "light" ? "Dark Graphite" : "Light Bone"}</span>
          </Button>
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 flex h-14 items-center justify-between gap-4 border-b border-border bg-background/85 px-6 backdrop-blur-md">
          <div className="flex min-w-0 items-center gap-2 text-xs">
            <span className="font-semibold text-accent-text">{activeLabel}</span>
            <span className="text-muted-foreground">·</span>
            <span className="truncate font-mono text-muted-foreground">
              {workspace?.packDir || "in-memory registry/store"}
            </span>
          </div>

          <div className="flex items-center gap-2.5">
            {workspace && (
              <Badge variant={workspace.writable ? "warning" : "success"} className="hidden sm:inline-flex">
                {workspace.writable ? "Writable (--write enabled)" : "Read-Only Disk (Session In-Memory)"}
              </Badge>
            )}
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void loadWorkspace()}
              disabled={refreshing}
            >
              <RefreshCw className={cn("h-3.5 w-3.5", refreshing && "animate-spin")} />
              <span>Reload Workspace</span>
            </Button>
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 space-y-6 px-6 py-7">
          {loadError && <ErrorBanner kind="error" message={loadError} />}

          {!workspace ? (
            <Card>
              <CardContent className="p-8 text-center text-sm text-muted-foreground">
                Loading Orphyl Studio workspace...
              </CardContent>
            </Card>
          ) : (
            <>
              {tab === "resolve" && <ResolveView workspace={workspace} />}
              {tab === "author" && (
                <AuthorView workspace={workspace} onWorkspaceChanged={loadWorkspace} />
              )}
              {tab === "overlay" && (
                <OverlayView workspace={workspace} onWorkspaceChanged={loadWorkspace} />
              )}
              {tab === "migrate" && (
                <MigrateView workspace={workspace} onWorkspaceChanged={loadWorkspace} />
              )}
              {tab === "kinds" && <KindsView workspace={workspace} />}
              {tab === "decision" && <DecisionView workspace={workspace} />}
              {tab === "transform" && <TransformView workspace={workspace} />}
              {tab === "template" && <TemplateView workspace={workspace} />}
              {tab === "workflow" && <WorkflowView workspace={workspace} />}
              {tab === "ui" && <UIView workspace={workspace} />}
            </>
          )}
        </main>
      </div>
    </div>
  );
}
