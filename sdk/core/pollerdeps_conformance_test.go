package core

// PollerDeps conformance: each adapter turns core.PollerDeps into its own
// poller in a bridge function (NewPoller). A field that the bridge does not
// read is dropped without an error: the host sets it and nothing happens.
// This test reads the source of each adapter and fails when a bridge does not
// read a PollerDeps field, unless pollerDepsKnownDrops lists that field for
// that adapter.
//
// The test fails in these cases:
//   - A new PollerDeps field is added and an adapter does not read it.
//     Bridge the field, or add it to pollerDepsKnownDrops for that adapter.
//   - An adapter stops reading a field that it read before.
//   - An adapter now reads a field that pollerDepsKnownDrops lists.
//     Remove the stale entry.
//   - A new adapter has a bridge and no entry in pollerDepsKnownDrops.
//
// "Reads" means that a function with a core.PollerDeps parameter has a
// selector on that parameter (deps.Logger). The test does not prove that the
// poller uses the value; the tests of each adapter do that.
//
// Stdlib-only (go/parser, go/ast): the test reads sdk/integrations as source
// files and imports no adapter, so sdk/core keeps its zero-dependency rule.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const integrationsDir = "../integrations"

// pollerDepsHooksOnlyGitHub lists the host hooks that only the github adapter
// bridges (issue #127).
var pollerDepsHooksOnlyGitHub = []string{
	"BoardSyncAuthAlert",
	"ExecutionChecker",
	"ExecutionMode",
	"ExecutionSaver",
	"IssueMetricsRecorder",
	"PollerMetrics",
	"PreFlightJudge",
	"ProjectPath",
	"RateLimitScheduler",
	"TaskChecker",
}

// pollerDepsSequentialTuning lists the sequential-mode fields. Only the github
// and gitlab adapters bridge them.
var pollerDepsSequentialTuning = []string{
	"PRPollInterval",
	"PRTimeout",
	"WaitForMerge",
}

// pollerDepsKnownDrops lists, for each adapter with a bridge, the PollerDeps
// fields that the bridge does not read. Each entry is a known gap, not a
// design decision: a host that sets one of these fields for that adapter gets
// no effect. Remove an entry in the change that bridges the field.
var pollerDepsKnownDrops = map[string][]string{
	"github":      nil,
	"gitlab":      joinFields(pollerDepsHooksOnlyGitHub, []string{"Logger"}),
	"plane":       joinFields(pollerDepsHooksOnlyGitHub, pollerDepsSequentialTuning),
	"jira":        joinFields(pollerDepsHooksOnlyGitHub, pollerDepsSequentialTuning, []string{"Logger"}),
	"asana":       joinFields(pollerDepsHooksOnlyGitHub, pollerDepsSequentialTuning, []string{"Logger"}),
	"linear":      joinFields(pollerDepsHooksOnlyGitHub, pollerDepsSequentialTuning, []string{"Logger"}),
	"azuredevops": joinFields(pollerDepsHooksOnlyGitHub, pollerDepsSequentialTuning, []string{"Logger"}),
}

func joinFields(groups ...[]string) []string {
	var out []string
	for _, g := range groups {
		out = append(out, g...)
	}
	sort.Strings(out)
	return out
}

func TestPollerDepsBridged(t *testing.T) {
	fields := pollerDepsFields(t, ".")
	if len(fields) == 0 {
		t.Fatal("no fields found in core.PollerDeps; the test cannot check anything")
	}
	isField := make(map[string]bool, len(fields))
	for _, f := range fields {
		isField[f] = true
	}

	bridges := adapterBridgeReads(t, integrationsDir)
	if len(bridges) == 0 {
		t.Fatalf("no adapter with a core.PollerDeps bridge found under %s", integrationsDir)
	}

	for adapter := range pollerDepsKnownDrops {
		if _, ok := bridges[adapter]; !ok {
			t.Errorf("pollerDepsKnownDrops names %q, but %s/%s has no function with a core.PollerDeps parameter; remove the entry",
				adapter, integrationsDir, adapter)
		}
	}

	adapters := make([]string, 0, len(bridges))
	for adapter := range bridges {
		adapters = append(adapters, adapter)
	}
	sort.Strings(adapters)

	for _, adapter := range adapters {
		reads := bridges[adapter]
		known, listed := pollerDepsKnownDrops[adapter]
		if !listed {
			t.Errorf("adapter %q has a core.PollerDeps bridge and no entry in pollerDepsKnownDrops; add one (nil when it reads each field)", adapter)
			continue
		}
		allowed := make(map[string]bool, len(known))
		for _, f := range known {
			if !isField[f] {
				t.Errorf("pollerDepsKnownDrops[%q] names %q, which is not a field of core.PollerDeps; remove it", adapter, f)
			}
			if allowed[f] {
				t.Errorf("pollerDepsKnownDrops[%q] names %q twice", adapter, f)
			}
			allowed[f] = true
		}
		for _, f := range fields {
			switch {
			case !reads[f] && !allowed[f]:
				t.Errorf("adapter %q drops core.PollerDeps.%s: its bridge does not read the field, so a host that sets it gets no effect and no error.\n"+
					"Bridge the field in sdk/integrations/%s, or add it to pollerDepsKnownDrops[%q] as a known gap.",
					adapter, f, adapter, adapter)
			case reads[f] && allowed[f]:
				t.Errorf("adapter %q now reads core.PollerDeps.%s; remove the stale entry from pollerDepsKnownDrops[%q]", adapter, f, adapter)
			}
		}
	}
}

// pollerDepsFields returns the field names of the PollerDeps struct declared
// in the package at dir, sorted.
func pollerDepsFields(t *testing.T, dir string) []string {
	t.Helper()
	var fields []string
	for _, file := range parseNonTestFiles(t, dir) {
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "PollerDeps" {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("core.PollerDeps is not a struct")
			}
			for _, f := range st.Fields.List {
				if len(f.Names) == 0 {
					t.Fatalf("core.PollerDeps has an embedded field; the conformance test does not support that")
				}
				for _, name := range f.Names {
					fields = append(fields, name.Name)
				}
			}
			return false
		})
	}
	sort.Strings(fields)
	return fields
}

// adapterBridgeReads returns, for each package directly under root that has a
// function with a core.PollerDeps parameter, the set of PollerDeps fields
// those functions read through that parameter.
func adapterBridgeReads(t *testing.T, root string) map[string]map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read %s: %v", root, err)
	}
	out := make(map[string]map[string]bool)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		for _, file := range parseNonTestFiles(t, dir) {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				for _, param := range pollerDepsParams(fn) {
					if out[e.Name()] == nil {
						out[e.Name()] = make(map[string]bool)
					}
					collectReads(t, dir, fn, param, out[e.Name()])
				}
			}
		}
	}
	return out
}

// pollerDepsParams returns the names of the parameters of fn that have the
// type core.PollerDeps or *core.PollerDeps.
func pollerDepsParams(fn *ast.FuncDecl) []string {
	var names []string
	for _, p := range fn.Type.Params.List {
		typ := p.Type
		if star, ok := typ.(*ast.StarExpr); ok {
			typ = star.X
		}
		sel, ok := typ.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "PollerDeps" {
			continue
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "core" {
			continue
		}
		for _, name := range p.Names {
			names = append(names, name.Name)
		}
	}
	return names
}

// collectReads records each field that fn reads through the parameter param.
// It fails the test when fn uses param in a way that is not a field read
// (for example a copy to a variable), because the test cannot follow the
// value there. A call that passes param to a function of the same package is
// permitted: that function has a core.PollerDeps parameter too, so the test
// reads it as well.
func collectReads(t *testing.T, dir string, fn *ast.FuncDecl, param string, reads map[string]bool) {
	t.Helper()
	selected := make(map[*ast.Ident]bool)
	passed := make(map[*ast.Ident]bool)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == param {
				selected[id] = true
				reads[x.Sel.Name] = true
			}
		case *ast.CallExpr:
			for _, arg := range x.Args {
				if id, ok := arg.(*ast.Ident); ok && id.Name == param {
					passed[id] = true
				}
			}
		}
		return true
	})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if ok && id.Name == param && !selected[id] && !passed[id] {
			t.Errorf("%s: func %s uses its core.PollerDeps parameter %q as a whole value; the conformance test can follow only field reads (%s.Field) and calls that pass it on",
				dir, fn.Name.Name, param, param)
		}
		return true
	})
}

// parseNonTestFiles parses each non-test .go file of the package at dir.
func parseNonTestFiles(t *testing.T, dir string) []*ast.File {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", dir, err)
	}
	var files []*ast.File
	for _, pkg := range pkgs {
		names := make([]string, 0, len(pkg.Files))
		for name := range pkg.Files {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			files = append(files, pkg.Files[name])
		}
	}
	return files
}
