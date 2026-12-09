package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const modulePath = "github.com/dhawalhost/orphyl"

type goPackage struct {
	ImportPath   string   `json:"ImportPath"`
	Imports      []string `json:"Imports"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

func listPackages(t *testing.T, patterns ...string) []goPackage {
	t.Helper()
	args := append([]string{"list", "-json"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = filepath.Clean("../..")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}

	var pkgs []goPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var pkg goPackage
		if err := dec.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("decode go list output: %v", err)
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs
}

func isStdlib(imp string) bool {
	first := strings.SplitN(imp, "/", 2)[0]
	return !strings.Contains(first, ".")
}

func isWithinPrefix(imp, prefix string) bool {
	return imp == prefix || strings.HasPrefix(imp, prefix+"/")
}

func allImports(p goPackage) []string {
	total := len(p.Imports) + len(p.TestImports) + len(p.XTestImports)
	out := make([]string, 0, total)
	out = append(out, p.Imports...)
	out = append(out, p.TestImports...)
	out = append(out, p.XTestImports...)
	return out
}

func TestEngineArchitectureBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./engine/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./engine/...")
	}

	approvedThirdParty := []string{
		"github.com/santhosh-tekuri/jsonschema/v6",
	}
	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) || isWithinPrefix(imp, modulePath+"/engine") {
				continue
			}
			allowedExternal := false
			for _, prefix := range approvedThirdParty {
				if isWithinPrefix(imp, prefix) {
					allowedExternal = true
					break
				}
			}
			if allowedExternal {
				continue
			}

			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Core boundary violation: %s imports forbidden sibling/platform package %q (only %s/engine and its subpackages are permitted)", pkg.ImportPath, imp, modulePath)
			} else {
				t.Errorf("Core dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("Core purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}

func TestLayer0PackagesDoNotImportPlatformModules(t *testing.T) {
	pkgs := listPackages(t, "./pack/...", "./migrate/...")
	if len(pkgs) == 0 {
		t.Fatal("expected packages under ./pack/... and ./migrate/...")
	}

	for _, pkg := range pkgs {
		ownRoot := modulePath + "/migrate"
		if isWithinPrefix(pkg.ImportPath, modulePath+"/pack") {
			ownRoot = modulePath + "/pack"
		}

		for _, imp := range allImports(pkg) {
			if !isWithinPrefix(imp, modulePath) {
				continue
			}
			if isWithinPrefix(imp, modulePath+"/engine") || isWithinPrefix(imp, ownRoot) {
				continue
			}
			t.Errorf("Layer 0 boundary violation: %s imports forbidden package %q (only %s/engine/* and %s/* are permitted)", pkg.ImportPath, imp, modulePath, ownRoot)
		}
	}
}

func TestDecisionPackagePurityAndBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./decision/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./decision/...")
	}

	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) || isWithinPrefix(imp, modulePath+"/engine") || isWithinPrefix(imp, modulePath+"/expr") || isWithinPrefix(imp, modulePath+"/decision") {
				continue
			}
			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Layer 2 boundary violation: %s imports forbidden internal package %q (only %s/engine/*, %s/expr/*, and %s/decision/* are permitted)", pkg.ImportPath, imp, modulePath, modulePath, modulePath)
			} else {
				t.Errorf("Decision dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("Decision purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}

func TestExprPackagePurityAndBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./expr/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./expr/...")
	}

	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) || isWithinPrefix(imp, modulePath+"/engine") || isWithinPrefix(imp, modulePath+"/expr") {
				continue
			}
			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Layer 1 boundary violation: %s imports forbidden internal package %q (only %s/engine/* and %s/expr/* are permitted)", pkg.ImportPath, imp, modulePath, modulePath)
			} else {
				t.Errorf("Expr dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("Expr purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}

func TestTransformPackagePurityAndBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./transform/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./transform/...")
	}

	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) || isWithinPrefix(imp, modulePath+"/engine") || isWithinPrefix(imp, modulePath+"/expr") || isWithinPrefix(imp, modulePath+"/transform") {
				continue
			}
			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Layer 2 boundary violation: %s imports forbidden internal package %q (only %s/engine/*, %s/expr/*, and %s/transform/* are permitted)", pkg.ImportPath, imp, modulePath, modulePath, modulePath)
			} else {
				t.Errorf("Transform dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("Transform purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}

func TestTemplatePackagePurityAndBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./template/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./template/...")
	}

	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) || isWithinPrefix(imp, modulePath+"/engine") || isWithinPrefix(imp, modulePath+"/expr") || isWithinPrefix(imp, modulePath+"/template") {
				continue
			}
			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Layer 2 boundary violation: %s imports forbidden internal package %q (only %s/engine/*, %s/expr/*, and %s/template/* are permitted)", pkg.ImportPath, imp, modulePath, modulePath, modulePath)
			} else {
				t.Errorf("Template dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("Template purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}

func TestWorkflowPackagePurityAndBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./workflow/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./workflow/...")
	}

	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) ||
				isWithinPrefix(imp, modulePath+"/engine") ||
				isWithinPrefix(imp, modulePath+"/expr") ||
				isWithinPrefix(imp, modulePath+"/decision") ||
				isWithinPrefix(imp, modulePath+"/transform") ||
				isWithinPrefix(imp, modulePath+"/template") ||
				isWithinPrefix(imp, modulePath+"/workflow") {
				continue
			}
			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Layer 2 boundary violation: %s imports forbidden internal package %q (only engine, expr, decision, transform, template, and workflow packages are permitted)", pkg.ImportPath, imp)
			} else {
				t.Errorf("Workflow dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("Workflow purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}

func TestUIPackagePurityAndBoundaries(t *testing.T) {
	pkgs := listPackages(t, "./ui/...")
	if len(pkgs) == 0 {
		t.Fatal("expected at least one package under ./ui/...")
	}

	forbiddenPurity := []string{
		"os",
		"net",
		"time",
		"math/rand",
		"crypto/rand",
	}

	for _, pkg := range pkgs {
		for _, imp := range allImports(pkg) {
			if isStdlib(imp) ||
				isWithinPrefix(imp, modulePath+"/engine") ||
				isWithinPrefix(imp, modulePath+"/expr") ||
				isWithinPrefix(imp, modulePath+"/ui") {
				continue
			}
			if isWithinPrefix(imp, modulePath) {
				t.Errorf("Layer 2 boundary violation: %s imports forbidden internal package %q (only engine, expr, and ui packages are permitted)", pkg.ImportPath, imp)
			} else {
				t.Errorf("UI dependency violation: %s imports unapproved third-party package %q", pkg.ImportPath, imp)
			}
		}

		for _, imp := range pkg.Imports {
			for _, forbidden := range forbiddenPurity {
				if isWithinPrefix(imp, forbidden) {
					t.Errorf("UI purity violation: %s imports forbidden I/O/clock/randomness package %q in production code", pkg.ImportPath, imp)
				}
			}
		}
	}
}
