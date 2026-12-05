// Package archtest checks the backend's dependency direction
// (backend/AGENTS.md, docs/design/overview.md#repository-layout):
//
//	cmd -> httpapi -> domain packages -> base packages
//
// It reads the import lists of every Go file, tests included, so a rule
// cannot be broken in a test helper either.
package archtest

import (
	"bufio"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type layer int

const (
	base layer = iota
	domain
	api
	command
)

// layers names the layer of each top-level package. A package under one of
// these (internal/works/workstest) takes its parent's layer. A new package
// must be added here, and to the diagram in backend/AGENTS.md.
var layers = map[string]layer{
	"migrations":         base,
	"internal/buildinfo": base,
	"internal/config":    base,
	"internal/httpx":     base,
	"internal/store":     base,
	"internal/tokens":    base,

	"internal/auth":      domain,
	"internal/downloads": domain,
	"internal/importer":  domain,
	"internal/jobs":      domain,
	"internal/mega":      domain,
	"internal/workindex": domain,
	"internal/works":     domain,

	"internal/httpapi":  api,
	"internal/archtest": base, // imports nothing

	"cmd/dltree": command,
}

// forbidden lists imports between packages of the same or a lower layer that
// are still not allowed, with the reason the failure message gives.
var forbidden = map[[2]string]string{
	{"internal/downloads", "internal/mega"}: "downloads runs MEGAcmd through its own interface; cmd/dltree/serve.go adapts *mega.Client to it",
	{"internal/mega", "internal/downloads"}: "mega knows nothing of the download queue; cmd/dltree/serve.go wires the two",
}

func TestImportBoundaries(t *testing.T) {
	root, module := moduleRoot(t)
	imports := map[string]map[string]bool{} // package dir -> imported module-relative paths
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (name == "testdata" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		if imports[pkg] == nil {
			imports[pkg] = map[string]bool{}
		}
		for _, spec := range f.Imports {
			p, _ := strconv.Unquote(spec.Path.Value)
			if dep, ok := strings.CutPrefix(p, module+"/"); ok {
				imports[pkg][dep] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	pkgs := make([]string, 0, len(imports))
	for pkg := range imports {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)
	for _, pkg := range pkgs {
		from, fromLayer, ok := owner(pkg)
		if !ok {
			t.Errorf("%s is in no layer: add it to layers in internal/archtest/boundaries_test.go and to the diagram in backend/AGENTS.md", pkg)
			continue
		}
		for dep := range imports[pkg] {
			to, toLayer, ok := owner(dep)
			if !ok || from == to {
				continue // an unknown dep is reported as its own package
			}
			if toLayer > fromLayer {
				t.Errorf("%s imports %s: dependencies point down only (cmd -> httpapi -> domain -> base; backend/AGENTS.md). Move the shared code down a layer or pass it in from cmd/dltree", pkg, dep)
			}
			if reason, bad := forbidden[[2]string{from, to}]; bad {
				t.Errorf("%s imports %s: %s", pkg, dep, reason)
			}
		}
	}
}

// owner returns the entry of layers that pkg is, or is under.
func owner(pkg string) (string, layer, bool) {
	for p := pkg; p != "."; p = filepath.ToSlash(filepath.Dir(p)) {
		if l, ok := layers[p]; ok {
			return p, l, true
		}
	}
	return "", 0, false
}

// moduleRoot finds go.mod above the working directory and returns its
// directory and module path.
func moduleRoot(t *testing.T) (string, string) {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		f, err := os.Open(filepath.Join(dir, "go.mod"))
		if err == nil {
			defer f.Close()
			s := bufio.NewScanner(f)
			for s.Scan() {
				if m, ok := strings.CutPrefix(strings.TrimSpace(s.Text()), "module "); ok {
					return dir, strings.TrimSpace(m)
				}
			}
			t.Fatal("go.mod has no module line")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the working directory")
		}
		dir = parent
	}
}
