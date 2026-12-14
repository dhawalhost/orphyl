package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
	"github.com/dhawalhost/orphyl/pack"
	"github.com/dhawalhost/orphyl/studio"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
	"github.com/dhawalhost/orphyl/ui"
	"github.com/dhawalhost/orphyl/workflow"
)

type multiFlag []string

func (m *multiFlag) String() string {
	return strings.Join(*m, ",")
}

func (m *multiFlag) Set(val string) error {
	*m = append(*m, val)
	return nil
}

var buildVersion = "dev"

type cliApp struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func main() {
	app := &cliApp{
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
	}
	os.Exit(app.run(os.Args[1:]))
}

func (a *cliApp) run(args []string) int {
	if len(args) < 1 {
		a.printUsage()
		return 2
	}

	subcmd := args[0]
	rest := args[1:]

	var err error
	switch subcmd {
	case "validate":
		err = a.runValidate(rest)
	case "graph":
		err = a.runGraph(rest)
	case "resolve":
		err = a.runResolve(rest)
	case "materialize":
		err = a.runMaterialize(rest)
	case "impact":
		err = a.runImpact(rest)
	case "bundle":
		err = a.runBundle(rest)
	case "diff":
		err = a.runDiff(rest)
	case "migrate":
		err = a.runMigrate(rest)
	case "evaluate":
		err = a.runEvaluate(rest)
	case "transform":
		err = a.runTransform(rest)
	case "render":
		err = a.runRender(rest)
	case "run":
		err = a.runWorkflow(rest)
	case "ui":
		err = a.runUI(rest)
	case "studio":
		err = a.runStudio(rest)
	case "version", "--version", "-v":
		fmt.Fprintf(a.stdout, "orphyl %s\n", buildVersion)
		return 0
	case "-h", "--help", "help":
		a.printUsage()
		return 0
	default:
		a.printUsage()
		return 2
	}

	if err != nil {
		a.printError(err)
		return 1
	}
	return 0
}

func (a *cliApp) printUsage() {
	fmt.Fprintln(a.stderr, `Usage: orphyl <command> [flags]

Commands:
  validate    --pack <dir>
  graph       --pack <dir> --root <kind>/<id>[@<version>]
  resolve     --pack <dir> --root <kind>/<id>[@<version>] [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  materialize --pack <dir> --root <kind>/<id>[@<version>] [--max-depth <n>] [--include-kind <k>]... [--exclude-kind <k>]... [--ref-key <key>] [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  impact      --pack <dir> --target <kind>/<id>[@<version>]
  bundle      freeze --pack <dir> --root <kind>/<id>[@<version>] [--out <file>] | verify --file <file>
  diff        --pack <dir> --root <kind>/<id>[@<version>] [--after-root <ref>] [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  migrate     --pack <dir> --migration <file> --target <kind>/<id>@<version> --new-version <v> [--overlay <file>]... [--overlay-version <v>] [--out-dir <dir>]
  evaluate    --pack <dir> --root <kind>/<id>[@<version>] (--input <file|-> | --validate-only) [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  transform   --pack <dir> --root <kind>/<id>[@<version>] (--input <file|-> | --validate-only) [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  render      --pack <dir> --root <kind>/<id>[@<version>] (--input <file|-> | --validate-only) [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  run         --pack <dir> --root <kind>/<id>[@<version>] (--input <file|-> | --validate-only) [--dry-run] [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  ui          --pack <dir> --root <kind>/<id>[@<version>] (--input <file|-> | --validate-only) [--scope <k=v>]... [--tenant <t>] [--env <e>] [--overlay <file>]...
  studio      --pack <dir> [--addr <host:port>] [--write]
  version     Print CLI build version`)
}

func (a *cliApp) runValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" {
		return fmt.Errorf("--pack is required")
	}

	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}
	if err := pack.ValidatePack(lp); err != nil {
		return err
	}

	kindRefs := make([]string, 0, len(lp.Kinds))
	for _, k := range lp.Kinds {
		kindRefs = append(kindRefs, k.Metadata.ID+"@"+k.Metadata.Version)
	}
	sort.Strings(kindRefs)

	defRefs := make([]string, 0, len(lp.Snapshots))
	for _, s := range lp.Store.All() {
		defRefs = append(defRefs, s.Definition.Ref().String())
	}

	out := map[string]any{
		"status":      "valid",
		"kindsCount":  len(kindRefs),
		"defsCount":   len(defRefs),
		"kinds":       kindRefs,
		"definitions": defRefs,
	}
	return a.writeJSON(out)
}

func (a *cliApp) runGraph(args []string) error {
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", "root reference (<kind>/<id>@<version>)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *rootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	root, err := engine.ParseAnyReference(*rootStr)
	if err != nil {
		return err
	}
	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}
	g, err := engine.BuildGraph(lp.Store, lp.Registry, root)
	if err != nil {
		return err
	}

	edges := make(map[string][]string, len(g.Edges))
	for k, deps := range g.Edges {
		list := make([]string, 0, len(deps))
		for _, d := range deps {
			list = append(list, d.String())
		}
		edges[k] = list
	}
	depsOut := make([]string, 0, len(g.Dependencies))
	for _, d := range g.Dependencies {
		depsOut = append(depsOut, d.String())
	}

	out := map[string]any{
		"root":         g.Root.String(),
		"dependencies": depsOut,
		"edges":        edges,
	}
	return a.writeJSON(out)
}

func (a *cliApp) runResolve(args []string) error {
	fs := flag.NewFlagSet("resolve", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", "root reference (<kind>/<id>@<version>)")
	tenant := fs.String("tenant", "", "shorthand for --scope tenant=<t>")
	env := fs.String("env", "", "shorthand for --scope environment=<e>")
	var scopePairs multiFlag
	fs.Var(&scopePairs, "scope", "scope label key=value (repeatable, e.g. --scope region=eu)")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file (repeatable; multiple overlays stack in order)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *rootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	scope, err := buildScope(scopePairs, *tenant, *env)
	if err != nil {
		return err
	}
	root, err := engine.ParseAnyReference(*rootStr)
	if err != nil {
		return err
	}
	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}

	overlays, err := loadOverlays(overlayPaths)
	if err != nil {
		return err
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	resolved, err := resolver.Resolve(root, scope, overlays)
	if err != nil {
		return err
	}
	return a.writeJSON(resolved)
}

func (a *cliApp) runMaterialize(args []string) error {
	fs := flag.NewFlagSet("materialize", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", "root reference (<kind>/<id>[@<version>])")
	maxDepth := fs.Int("max-depth", 0, "maximum expansion depth (<=0 expands full graph)")
	refKey := fs.String("ref-key", "", "optional key name to annotate expanded objects with their canonical reference")
	tenant := fs.String("tenant", "", "shorthand for --scope tenant=<t>")
	env := fs.String("env", "", "shorthand for --scope environment=<e>")
	var includeKinds multiFlag
	fs.Var(&includeKinds, "include-kind", "kind ID to expand (repeatable; empty expands all)")
	var excludeKinds multiFlag
	fs.Var(&excludeKinds, "exclude-kind", "kind ID to leave unexpanded (repeatable)")
	var scopePairs multiFlag
	fs.Var(&scopePairs, "scope", "scope label key=value (repeatable)")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *rootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	scope, err := buildScope(scopePairs, *tenant, *env)
	if err != nil {
		return err
	}
	root, err := engine.ParseAnyReference(*rootStr)
	if err != nil {
		return err
	}
	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}
	overlays, err := loadOverlays(overlayPaths)
	if err != nil {
		return err
	}

	resolved, err := engine.NewResolver(lp.Registry, lp.Store).Resolve(root, scope, overlays)
	if err != nil {
		return err
	}
	mat, err := engine.Materialize(lp.Registry, resolved, engine.MaterializeOptions{
		MaxDepth:         *maxDepth,
		IncludeKinds:     includeKinds,
		ExcludeKinds:     excludeKinds,
		RefAnnotationKey: *refKey,
	})
	if err != nil {
		return err
	}
	return a.writeJSON(mat)
}

func (a *cliApp) runImpact(args []string) error {
	fs := flag.NewFlagSet("impact", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	targetStr := fs.String("target", "", "target reference (<kind>/<id>[@<version>])")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *targetStr == "" {
		return fmt.Errorf("--pack and --target are required")
	}

	target, err := engine.ParseAnyReference(*targetStr)
	if err != nil {
		return err
	}
	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}
	report, err := lp.Store.FindDependents(target)
	if err != nil {
		return err
	}
	return a.writeJSON(report)
}

func (a *cliApp) runBundle(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("bundle subcommand is required: freeze or verify")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "freeze":
		fs := flag.NewFlagSet("bundle freeze", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		packDir := fs.String("pack", "", "path to pack directory")
		rootStr := fs.String("root", "", "root reference (<kind>/<id>[@<version>])")
		outPath := fs.String("out", "", "optional output file path for frozen bundle JSON")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if *packDir == "" || *rootStr == "" {
			return fmt.Errorf("--pack and --root are required")
		}
		root, err := engine.ParseAnyReference(*rootStr)
		if err != nil {
			return err
		}
		lp, err := pack.LoadDir(*packDir)
		if err != nil {
			return err
		}
		bundle, err := engine.FreezeBundle(lp.Store, lp.Registry, root)
		if err != nil {
			return err
		}
		if *outPath != "" {
			b, err := json.MarshalIndent(bundle, "", "  ")
			if err != nil {
				return err
			}
			if err := os.WriteFile(*outPath, append(b, '\n'), 0o644); err != nil {
				return fmt.Errorf("write bundle file: %w", err)
			}
			return a.writeJSON(map[string]any{
				"status":      "frozen",
				"root":        bundle.Root.String(),
				"contentHash": bundle.ContentHash,
				"out":         *outPath,
			})
		}
		return a.writeJSON(bundle)

	case "verify":
		fs := flag.NewFlagSet("bundle verify", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		filePath := fs.String("file", "", "path to frozen bundle JSON file")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if *filePath == "" {
			return fmt.Errorf("--file is required")
		}
		raw, err := os.ReadFile(*filePath)
		if err != nil {
			return fmt.Errorf("read bundle file: %w", err)
		}
		var bundle engine.Bundle
		if err := json.Unmarshal(raw, &bundle); err != nil {
			return fmt.Errorf("decode bundle JSON: %w", err)
		}
		if err := engine.VerifyBundle(bundle); err != nil {
			return err
		}
		return a.writeJSON(map[string]any{
			"status":         "valid",
			"root":           bundle.Root.String(),
			"contentHash":    bundle.ContentHash,
			"snapshotsCount": len(bundle.Snapshots),
		})

	default:
		return fmt.Errorf("unknown bundle subcommand %q; expected freeze or verify", sub)
	}
}

func (a *cliApp) runDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	beforeRootStr := fs.String("root", "", "before root reference (<kind>/<id>@<version>)")
	afterRootStr := fs.String("after-root", "", "optional after root reference (defaults to --root)")
	tenant := fs.String("tenant", "", "shorthand for --scope tenant=<t>")
	env := fs.String("env", "", "shorthand for --scope environment=<e>")
	var scopePairs multiFlag
	fs.Var(&scopePairs, "scope", "scope label key=value for after graph (repeatable)")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file for after graph (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *beforeRootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	scope, err := buildScope(scopePairs, *tenant, *env)
	if err != nil {
		return err
	}
	beforeRoot, err := engine.ParseAnyReference(*beforeRootStr)
	if err != nil {
		return err
	}
	afterRoot := beforeRoot
	if *afterRootStr != "" {
		afterRoot, err = engine.ParseAnyReference(*afterRootStr)
		if err != nil {
			return err
		}
	}

	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}
	overlays, err := loadOverlays(overlayPaths)
	if err != nil {
		return err
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	beforeGraph, err := resolver.Resolve(beforeRoot, engine.Scope{}, nil)
	if err != nil {
		return err
	}
	afterGraph, err := resolver.Resolve(afterRoot, scope, overlays)
	if err != nil {
		return err
	}

	diff, err := engine.DiffGraphs(beforeGraph, afterGraph)
	if err != nil {
		return err
	}
	return a.writeJSON(diff)
}

func (a *cliApp) runMigrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	migrationPath := fs.String("migration", "", "path to migration JSON file")
	targetStr := fs.String("target", "", "source definition reference (<kind>/<id>@<version>)")
	newVersion := fs.String("new-version", "", "target version for migrated definition")
	overlayVersion := fs.String("overlay-version", "", "optional version for migrated overlays (defaults to --new-version)")
	outDir := fs.String("out-dir", "", "optional directory to write new definition and overlay JSON files")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file targeting --target (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *migrationPath == "" || *targetStr == "" || *newVersion == "" {
		return fmt.Errorf("--pack, --migration, --target, and --new-version are required")
	}

	target, err := engine.ParseReference(*targetStr)
	if err != nil {
		return err
	}
	lp, err := pack.LoadDir(*packDir)
	if err != nil {
		return err
	}
	m, err := migrate.LoadFile(*migrationPath)
	if err != nil {
		return err
	}
	overlays, err := loadOverlays(overlayPaths)
	if err != nil {
		return err
	}

	res, err := migrate.Run(lp.Store, lp.Registry, m, migrate.Options{
		Target:            target,
		NewVersion:        *newVersion,
		NewOverlayVersion: *overlayVersion,
		Overlays:          overlays,
	})
	if err != nil {
		return err
	}

	if *outDir != "" {
		written, err := migrate.WriteResult(*outDir, res)
		if err != nil {
			return err
		}
		return a.writeJSON(struct {
			migrate.Result
			WrittenFiles []string `json:"writtenFiles"`
		}{
			Result:       res,
			WrittenFiles: written,
		})
	}
	return a.writeJSON(res)
}

func (a *cliApp) runStudio(args []string) error {
	fs := flag.NewFlagSet("studio", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address")
	write := fs.Bool("write", false, "persist authored Definitions, Overlays, and Migrations to --pack directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" {
		return fmt.Errorf("--pack is required")
	}

	srv, err := studio.NewServerFromPack(*packDir, studio.Options{Writable: *write})
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		mode := "read-only disk (session in-memory)"
		if *write {
			mode = "writable (--write enabled)"
		}
		fmt.Fprintf(a.stderr, "Orphyl Studio listening on http://%s (pack: %s, mode: %s)\n", *addr, *packDir, mode)
		if lErr := httpSrv.ListenAndServe(); lErr != nil && !errors.Is(lErr, http.ErrServerClosed) {
			errCh <- lErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	case lErr := <-errCh:
		return lErr
	}
}

func (a *cliApp) runEvaluate(args []string) error {
	return a.runGraphInputCommand(
		"evaluate",
		"decision table reference (<kind>/<id>@<version>)",
		"validate decision table and param pointers without evaluating input",
		args,
		decision.Validate,
		func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
			return decision.Evaluate(resolved, input)
		},
	)
}

func (a *cliApp) runTransform(args []string) error {
	return a.runGraphInputCommand(
		"transform",
		"transform pipeline reference (<kind>/<id>@<version>)",
		"validate transform pipeline and param pointers without executing input",
		args,
		transform.Validate,
		func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
			return transform.Execute(resolved, input)
		},
	)
}

func (a *cliApp) runRender(args []string) error {
	return a.runGraphInputCommand(
		"render",
		"template spec reference (<kind>/<id>@<version>)",
		"validate template syntax, slots, and param pointers without rendering input",
		args,
		template.Validate,
		func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
			return template.Render(resolved, input)
		},
	)
}

func (a *cliApp) runUI(args []string) error {
	return a.runGraphInputCommand(
		"ui",
		"ui spec reference (<kind>/<id>@<version>)",
		"validate dynamic UI schema, expressions, labels, and param pointers without evaluating input",
		args,
		ui.Validate,
		func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
			return ui.Evaluate(resolved, input)
		},
	)
}

func (a *cliApp) runWorkflow(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", "workflow spec reference (<kind>/<id>@<version>)")
	inputPath := fs.String("input", "", "runtime input JSON file path (or '-' for stdin)")
	validateOnly := fs.Bool("validate-only", false, "validate workflow DAG, refs, expressions, and param pointers without executing input")
	dryRun := fs.Bool("dry-run", false, "execute workflow without invoking host action callbacks (action steps record status dry_run)")
	tenant := fs.String("tenant", "", "shorthand for --scope tenant=<t>")
	env := fs.String("env", "", "shorthand for --scope environment=<e>")
	var scopePairs multiFlag
	fs.Var(&scopePairs, "scope", "scope label key=value (repeatable)")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return a.execGraphInputFlags(
		*packDir, *rootStr, *inputPath, *validateOnly,
		*tenant, *env, scopePairs, overlayPaths,
		workflow.Validate,
		func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
			return workflow.RunWithOptions(context.Background(), resolved, input, workflow.RunOptions{DryRun: *dryRun})
		},
	)
}

func (a *cliApp) runGraphInputCommand(
	name, rootUsage, validateUsage string,
	args []string,
	validateFn func(engine.ResolvedGraph) error,
	execFn func(engine.ResolvedGraph, json.RawMessage) (any, error),
) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", rootUsage)
	inputPath := fs.String("input", "", "runtime input JSON file path (or '-' for stdin)")
	validateOnly := fs.Bool("validate-only", false, validateUsage)
	tenant := fs.String("tenant", "", "shorthand for --scope tenant=<t>")
	env := fs.String("env", "", "shorthand for --scope environment=<e>")
	var scopePairs multiFlag
	fs.Var(&scopePairs, "scope", "scope label key=value (repeatable)")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return a.execGraphInputFlags(
		*packDir, *rootStr, *inputPath, *validateOnly,
		*tenant, *env, scopePairs, overlayPaths,
		validateFn, execFn,
	)
}

func (a *cliApp) execGraphInputFlags(
	packDir, rootStr, inputPath string,
	validateOnly bool,
	tenant, env string,
	scopePairs, overlayPaths []string,
	validateFn func(engine.ResolvedGraph) error,
	execFn func(engine.ResolvedGraph, json.RawMessage) (any, error),
) error {
	if packDir == "" || rootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}
	if !validateOnly && strings.TrimSpace(inputPath) == "" {
		return fmt.Errorf("--input or --validate-only is required")
	}

	scope, err := buildScope(scopePairs, tenant, env)
	if err != nil {
		return err
	}
	root, err := engine.ParseAnyReference(rootStr)
	if err != nil {
		return err
	}
	lp, err := pack.LoadDir(packDir)
	if err != nil {
		return err
	}
	overlays, err := loadOverlays(overlayPaths)
	if err != nil {
		return err
	}

	resolved, err := engine.NewResolver(lp.Registry, lp.Store).Resolve(root, scope, overlays)
	if err != nil {
		return err
	}

	if validateOnly {
		if err := validateFn(resolved); err != nil {
			return err
		}
		return a.writeJSON(map[string]any{
			"status": "valid",
			"root":   root.String(),
		})
	}

	var inputBytes []byte
	if inputPath == "-" {
		inputBytes, err = io.ReadAll(a.stdin)
	} else {
		inputBytes, err = os.ReadFile(inputPath)
	}
	if err != nil {
		return fmt.Errorf("read input JSON: %w", err)
	}

	res, err := execFn(resolved, inputBytes)
	if err != nil {
		return err
	}
	return a.writeJSON(res)
}

func buildScope(pairs []string, tenant, env string) (engine.Scope, error) {
	scope := make(engine.Scope)
	for _, raw := range pairs {
		k, v, ok := strings.Cut(raw, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("invalid --scope %q; expected key=value with non-empty key and value", raw)
		}
		scope[k] = v
	}
	if strings.TrimSpace(tenant) != "" {
		scope["tenant"] = tenant
	}
	if strings.TrimSpace(env) != "" {
		scope["environment"] = env
	}
	return scope, nil
}

func loadOverlays(paths []string) ([]engine.Overlay, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	overlays := make([]engine.Overlay, 0, len(paths))
	for _, p := range paths {
		ov, err := pack.LoadOverlayFile(p)
		if err != nil {
			return nil, err
		}
		overlays = append(overlays, ov)
	}
	return overlays, nil
}

func (a *cliApp) writeJSON(v any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *cliApp) printError(err error) {
	var engErr *engine.Error
	if errors.As(err, &engErr) {
		b, mErr := json.MarshalIndent(engErr, "", "  ")
		if mErr == nil {
			fmt.Fprintln(a.stderr, string(b))
			return
		}
	}
	fmt.Fprintln(a.stderr, err.Error())
}
