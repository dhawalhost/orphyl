package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
	"github.com/dhawalhost/orphyl/pack"
)

type multiFlag []string

func (m *multiFlag) String() string {
	return strings.Join(*m, ",")
}

func (m *multiFlag) Set(val string) error {
	*m = append(*m, val)
	return nil
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	subcmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch subcmd {
	case "validate":
		err = runValidate(args)
	case "graph":
		err = runGraph(args)
	case "resolve":
		err = runResolve(args)
	case "diff":
		err = runDiff(args)
	case "migrate":
		err = runMigrate(args)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		printUsage()
		os.Exit(2)
	}

	if err != nil {
		printError(err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `Usage: orphyl <command> [flags]

Commands:
  validate  --pack <dir>
  graph     --pack <dir> --root <kind>/<id>@<version>
  resolve   --pack <dir> --root <kind>/<id>@<version> [--tenant <t>] [--env <e>] [--overlay <file>]...
  diff      --pack <dir> --root <kind>/<id>@<version> [--after-root <ref>] [--tenant <t>] [--env <e>] [--overlay <file>]...
  migrate   --pack <dir> --migration <file> --target <kind>/<id>@<version> --new-version <v> [--overlay <file>]... [--overlay-version <v>] [--out-dir <dir>]`)
}

func runValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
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
	return writeJSON(out)
}

func runGraph(args []string) error {
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", "root reference (<kind>/<id>@<version>)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *rootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	root, err := engine.ParseReference(*rootStr)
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
	return writeJSON(out)
}

func runResolve(args []string) error {
	fs := flag.NewFlagSet("resolve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	rootStr := fs.String("root", "", "root reference (<kind>/<id>@<version>)")
	tenant := fs.String("tenant", "", "tenant scope")
	env := fs.String("env", "", "environment scope")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file (repeatable, max 1 per target definition)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *rootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	root, err := engine.ParseReference(*rootStr)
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
	resolved, err := resolver.Resolve(root, engine.Scope{Tenant: *tenant, Environment: *env}, overlays)
	if err != nil {
		return err
	}
	return writeJSON(resolved)
}

func runDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	packDir := fs.String("pack", "", "path to pack directory")
	beforeRootStr := fs.String("root", "", "before root reference (<kind>/<id>@<version>)")
	afterRootStr := fs.String("after-root", "", "optional after root reference (defaults to --root)")
	tenant := fs.String("tenant", "", "tenant scope for after graph")
	env := fs.String("env", "", "environment scope for after graph")
	var overlayPaths multiFlag
	fs.Var(&overlayPaths, "overlay", "explicit overlay JSON file for after graph (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packDir == "" || *beforeRootStr == "" {
		return fmt.Errorf("--pack and --root are required")
	}

	beforeRoot, err := engine.ParseReference(*beforeRootStr)
	if err != nil {
		return err
	}
	afterRoot := beforeRoot
	if *afterRootStr != "" {
		afterRoot, err = engine.ParseReference(*afterRootStr)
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
	afterGraph, err := resolver.Resolve(afterRoot, engine.Scope{Tenant: *tenant, Environment: *env}, overlays)
	if err != nil {
		return err
	}

	diff, err := engine.DiffGraphs(beforeGraph, afterGraph)
	if err != nil {
		return err
	}
	return writeJSON(diff)
}

func runMigrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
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
		return writeJSON(struct {
			migrate.Result
			WrittenFiles []string `json:"writtenFiles"`
		}{
			Result:       res,
			WrittenFiles: written,
		})
	}
	return writeJSON(res)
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

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printError(err error) {
	var engErr *engine.Error
	if errors.As(err, &engErr) {
		b, mErr := json.MarshalIndent(engErr, "", "  ")
		if mErr == nil {
			fmt.Fprintln(os.Stderr, string(b))
			return
		}
	}
	fmt.Fprintln(os.Stderr, err.Error())
}
