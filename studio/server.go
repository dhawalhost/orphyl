package studio

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"sync"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
	"github.com/dhawalhost/orphyl/pack"
)

//go:generate npm --prefix ui run build
//go:embed all:web/dist
var webFS embed.FS

// Server hosts the Orphyl Studio HTTP API and embedded schema-driven Web UI on top
// of Orphyl Core (engine, pack, migrate).
type Server struct {
	packDir  string
	writable bool
	registry *engine.KindRegistry
	store    *engine.DefinitionStore

	mu         sync.RWMutex
	overlays   map[string]engine.Overlay
	migrations map[string]migrate.Migration
}

// NewServer constructs an in-memory Studio Server over an initialized KindRegistry and DefinitionStore.
func NewServer(
	registry *engine.KindRegistry,
	store *engine.DefinitionStore,
	overlays []engine.Overlay,
	migrations []migrate.Migration,
	opts Options,
) (*Server, error) {
	if registry == nil || store == nil {
		return nil, fmt.Errorf("studio requires non-nil registry and store")
	}

	ovMap := make(map[string]engine.Overlay, len(overlays))
	for _, ov := range overlays {
		if err := engine.ValidateOverlayEnvelope(ov); err != nil {
			return nil, err
		}
		ovMap[overlayKey(ov)] = ov
	}

	migMap := make(map[string]migrate.Migration, len(migrations))
	for _, m := range migrations {
		if err := migrate.ValidateMigration(m); err != nil {
			return nil, err
		}
		migMap[m.Artifact()] = m
	}

	return &Server{
		packDir:    opts.PackDir,
		writable:   opts.Writable,
		registry:   registry,
		store:      store,
		overlays:   ovMap,
		migrations: migMap,
	}, nil
}

// NewServerFromPack loads and validates a pack directory (plus optional migrations/)
// and constructs a Studio Server.
func NewServerFromPack(packDir string, opts Options) (*Server, error) {
	lp, err := pack.LoadDir(packDir)
	if err != nil {
		return nil, err
	}
	if err := pack.ValidatePack(lp); err != nil {
		return nil, err
	}
	migrations, err := loadMigrationsDir(packDir)
	if err != nil {
		return nil, err
	}
	if opts.PackDir == "" {
		opts.PackDir = packDir
	}
	return NewServer(lp.Registry, lp.Store, lp.Overlays, migrations, opts)
}

// Handler returns the http.Handler serving the Studio API and embedded Web UI.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/healthz", s.handleHealthz)
	mux.HandleFunc("GET /api/v1/workspace", s.handleWorkspace)
	mux.HandleFunc("GET /api/v1/graph", s.handleGraph)
	mux.HandleFunc("GET /api/v1/impact", s.handleImpact)
	mux.HandleFunc("POST /api/v1/resolve", s.handleResolve)
	mux.HandleFunc("POST /api/v1/materialize", s.handleMaterialize)
	mux.HandleFunc("POST /api/v1/bundle", s.handleBundleFreeze)
	mux.HandleFunc("POST /api/v1/diff", s.handleDiff)
	mux.HandleFunc("POST /api/v1/definitions", s.handleDefinitions)
	mux.HandleFunc("POST /api/v1/overlays", s.handleOverlays)
	mux.HandleFunc("POST /api/v1/migrations/run", s.handleMigrationRun)
	mux.HandleFunc("POST /api/v1/decisions/evaluate", s.handleDecisionEvaluate)
	mux.HandleFunc("POST /api/v1/transforms/execute", s.handleTransformExecute)
	mux.HandleFunc("POST /api/v1/templates/render", s.handleTemplateRender)
	mux.HandleFunc("POST /api/v1/workflows/run", s.handleWorkflowRun)
	mux.HandleFunc("POST /api/v1/ui/evaluate", s.handleUIEvaluate)

	subFS, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		panic(fmt.Sprintf("studio embedded web assets missing: %v", err))
	}
	staticHandler := http.FileServer(http.FS(subFS))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown API endpoint"})
			return
		}
		staticHandler.ServeHTTP(w, r)
	}))

	return mux
}

func overlayKey(ov engine.Overlay) string {
	return fmt.Sprintf("%s/%s@%s", engine.OverlayType, ov.Metadata.ID, ov.Metadata.Version)
}
