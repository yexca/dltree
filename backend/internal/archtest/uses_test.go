package archtest

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// singlePlace lists what only one place may use, so that every other file
// goes through that place. Test files are exempt.
var singlePlace = []struct {
	use     string   // "import/path.Name"
	allowed []string // files, or directories ending in "/", relative to backend/
	instead string
}{
	{"os/exec.Command", nil, "use exec.CommandContext in internal/mega's Client.command, so a canceled context ends the process"},
	{"os/exec.CommandContext", []string{"internal/mega/exec.go"},
		"start mega-* with internal/mega's Client.command, which refuses native Windows and kills the process group"},
	{"os.Getenv", nil, "add the variable to config.Config (internal/config) and pass the value in"},
	{"os.Environ", nil, "add the variable to config.Config (internal/config) and pass the value in"},
	{"os.LookupEnv", []string{"cmd/dltree/"}, "add the variable to config.Config (internal/config) and pass the value in"},
	{"time.RFC3339", []string{"internal/store/store.go"}, "use store.Now, store.Timestamp, or store.ParseTimestamp"},
	{"net/http.Error", nil, "answer with httpx.WriteError, which keeps the documented error shape"},
}

// sqlMethods run or begin SQL. Query counts only with arguments, which leaves
// out url.URL.Query().
var sqlMethods = map[string]bool{
	"Begin": true, "BeginTx": true, "BeginWrite": true,
	"Exec": true, "ExecContext": true, "Prepare": true, "PrepareContext": true,
	"Query": true, "QueryContext": true, "QueryRow": true, "QueryRowContext": true,
}

// noSQL are the directories that call domain packages instead of the database.
var noSQL = []string{"cmd/", "internal/httpapi/"}

// maxLines keeps a file from growing until every change lands in it.
const maxLines = 800

func TestSinglePlaceUses(t *testing.T) {
	eachSource(t, func(path string, src []byte) {
		for _, finding := range checkSource(t, path, src) {
			t.Error(finding)
		}
	})
}

func TestFileSize(t *testing.T) {
	eachSource(t, func(path string, src []byte) {
		if n := bytes.Count(src, []byte("\n")); n > maxLines {
			t.Errorf("%s has %d lines, more than %d: move one responsibility into a file of its own", path, n, maxLines)
		}
	})
}

// The checks above pass on clean code whether or not they work, so this one
// feeds them code that breaks every rule.
func TestCheckSourceFindsEachUse(t *testing.T) {
	const src = `package x

import (
	"net/http"
	"os"
	run "os/exec"
	"time"
)

func f(w http.ResponseWriter, r *http.Request) {
	run.Command("a")
	run.CommandContext(r.Context(), "a")
	_ = os.Getenv("A")
	_ = os.Environ()
	load(os.LookupEnv)
	_ = time.Now().Format(time.RFC3339)
	http.Error(w, "a", 500)
	_ = r.URL.Query()
	db.Read.QueryRowContext(r.Context(), "SELECT 1")
	db.Read.Query("SELECT 1")
}
`
	if got, want := len(checkSource(t, "internal/httpapi/x.go", []byte(src))), len(singlePlace)+2; got != want {
		t.Errorf("%d findings in internal/httpapi, want %d", got, want)
	}
	if got, want := len(checkSource(t, "internal/works/x.go", []byte(src))), len(singlePlace); got != want {
		t.Errorf("%d findings in internal/works, want %d", got, want)
	}
}

// checkSource reports each use in src that singlePlace or noSQL forbids there.
func checkSource(t *testing.T, path string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	imports := map[string]string{} // name in this file -> import path
	for _, spec := range f.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imports[name] = p
	}
	in := func(places []string) bool {
		return slices.ContainsFunc(places, func(place string) bool {
			return path == place || strings.HasSuffix(place, "/") && strings.HasPrefix(path, place)
		})
	}
	var findings []string
	report := func(n ast.Node, text string) {
		findings = append(findings, path+":"+strconv.Itoa(fset.Position(n.Pos()).Line)+": "+text+" (backend/AGENTS.md)")
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			pkg, ok := n.X.(*ast.Ident)
			if !ok {
				return true
			}
			use := imports[pkg.Name] + "." + n.Sel.Name
			for _, rule := range singlePlace {
				if rule.use == use && !in(rule.allowed) {
					report(n, use+": "+rule.instead)
				}
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if ok && sqlMethods[sel.Sel.Name] && (sel.Sel.Name != "Query" || len(n.Args) > 0) && in(noSQL) {
				report(n, sel.Sel.Name+": put the statement in the domain package that owns the table and call that")
			}
		}
		return true
	})
	return findings
}

// eachSource calls visit for every Go file but the tests, with its path
// relative to backend/.
func eachSource(t *testing.T, visit func(path string, src []byte)) {
	t.Helper()
	root, _ := moduleRoot(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		visit(filepath.ToSlash(rel), src)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
