package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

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
  resolve   --pack <dir> --root <kind>/<id>@<version> [--tenant <t>] [--env <e>] [--overlay <file>]`)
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
	overlayPath := fs.String("overlay", "", "optional explicit overlay JSON file")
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

	var overlays []engine.Overlay
	if *overlayPath != "" {
		ov, err := pack.LoadOverlayFile(*overlayPath)
		if err != nil {
			return err
		}
		overlays = append(overlays, ov)
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	resolved, err := resolver.Resolve(root, engine.Scope{Tenant: *tenant, Environment: *env}, overlays)
	if err != nil {
		return err
	}
	return writeJSON(resolved)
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
