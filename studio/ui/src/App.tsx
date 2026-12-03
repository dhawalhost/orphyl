import { useCallback, useEffect, useState } from "react";
import {
  BookOpen,
  FilePlus2,
  GitBranch,
  Layers,
  RefreshCw,
  SlidersHorizontal,
} from "lucide-react";
import { ErrorBanner } from "./components/ErrorBanner";
import { apiRequest } from "./lib/api";
import type { WorkspaceResponse } from "./types/api";
import { AuthorView } from "./views/AuthorView";
import { KindsView } from "./views/KindsView";
import { MigrateView } from "./views/MigrateView";
import { OverlayView } from "./views/OverlayView";
import { ResolveView } from "./views/ResolveView";

type TabID = "resolve" | "author" | "overlay" | "migrate" | "kinds";

const NAV_ITEMS: Array<{ id: TabID; label: string; Icon: typeof GitBranch }> = [
  { id: "resolve", label: "Graph & Resolve", Icon: GitBranch },
  { id: "author", label: "Author Definition", Icon: FilePlus2 },
  { id: "overlay", label: "Overlay Builder", Icon: SlidersHorizontal },
  { id: "migrate", label: "Migrations", Icon: Layers },
  { id: "kinds", label: "Kinds Catalog", Icon: BookOpen },
];

export default function App() {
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

  return (
    <div className="min-h-screen bg-slate-50 text-slate-900">
      <header className="sticky top-0 z-20 flex items-center justify-between border-b border-slate-200 bg-white px-5 py-3">
        <div className="flex items-center gap-3">
          <div className="grid h-9 w-9 place-items-center rounded-lg bg-blue-700 text-base font-bold text-white">
            O
          </div>
          <div>
            <div className="text-sm font-bold text-slate-900">Orphyl Studio</div>
            <div className="font-mono text-xs text-slate-500">
              {workspace?.packDir || "in-memory registry/store"}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2.5">
          {workspace && (
            <span
              className={`rounded-full px-3 py-1 text-xs font-semibold ${
                workspace.writable
                  ? "bg-amber-50 text-amber-800"
                  : "bg-emerald-50 text-emerald-700"
              }`}
            >
              {workspace.writable
                ? "Writable (--write enabled)"
                : "Read-Only Disk (Session In-Memory)"}
            </span>
          )}
          <button
            type="button"
            onClick={() => void loadWorkspace()}
            disabled={refreshing}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? "animate-spin" : ""}`} />
            Reload Workspace
          </button>
        </div>
      </header>

      <div className="grid min-h-[calc(100vh-61px)] grid-cols-1 md:grid-cols-[224px_1fr]">
        <aside className="flex flex-col justify-between border-b border-slate-200 bg-white p-3 md:border-r md:border-b-0">
          <nav className="flex flex-col gap-1" aria-label="Studio navigation">
            {NAV_ITEMS.map(({ id, label, Icon }) => {
              const active = tab === id;
              return (
                <button
                  key={id}
                  type="button"
                  onClick={() => setTab(id)}
                  className={`flex items-center gap-2.5 rounded-lg px-3 py-2 text-left text-sm transition ${
                    active
                      ? "bg-blue-50 font-semibold text-blue-700"
                      : "font-medium text-slate-700 hover:bg-slate-100"
                  }`}
                >
                  <Icon className="h-4 w-4 shrink-0" />
                  <span>{label}</span>
                </button>
              );
            })}
          </nav>

          {workspace && (
            <div className="mt-6 rounded-lg bg-slate-100 p-3 text-xs text-slate-600">
              <div>
                <strong className="text-slate-900">{workspace.kinds.length}</strong>{" "}
                Kinds
              </div>
              <div>
                <strong className="text-slate-900">
                  {workspace.definitions.length}
                </strong>{" "}
                Definitions
              </div>
              <div>
                <strong className="text-slate-900">
                  {workspace.overlays.length}
                </strong>{" "}
                Overlays
              </div>
              <div>
                <strong className="text-slate-900">
                  {workspace.migrations.length}
                </strong>{" "}
                Migrations
              </div>
            </div>
          )}
        </aside>

        <main className="mx-auto w-full max-w-7xl p-5 md:p-6">
          {loadError && (
            <div className="mb-4">
              <ErrorBanner kind="error" message={loadError} />
            </div>
          )}

          {!workspace ? (
            <div className="rounded-xl border border-slate-200 bg-white p-8 text-center text-sm text-slate-500">
              Loading Orphyl Studio workspace...
            </div>
          ) : (
            <>
              {tab === "resolve" && <ResolveView workspace={workspace} />}
              {tab === "author" && (
                <AuthorView
                  workspace={workspace}
                  onWorkspaceChanged={loadWorkspace}
                />
              )}
              {tab === "overlay" && (
                <OverlayView
                  workspace={workspace}
                  onWorkspaceChanged={loadWorkspace}
                />
              )}
              {tab === "migrate" && (
                <MigrateView
                  workspace={workspace}
                  onWorkspaceChanged={loadWorkspace}
                />
              )}
              {tab === "kinds" && <KindsView workspace={workspace} />}
            </>
          )}
        </main>
      </div>
    </div>
  );
}
