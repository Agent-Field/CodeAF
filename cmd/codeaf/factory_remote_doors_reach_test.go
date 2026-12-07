package main

import (
	"bufio"
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

// THE SERVER RUNNER NEVER READS A LOCAL GITHUB TOKEN THROUGH THE REMOTE JOB
// DOORS. factoryLocalJobs builds a door for each job a worker on this machine
// holds for a remote factory, and its refetch reads this machine's own GitHub
// token. That is a person's window's path: it is reached only through
// factoryConnection.compose, which only the window seams
// (factoryLaunchSeam, factoryAttachedSeam) call, and those have no caller
// outside tests today. The test reads this platform's build. This test
// type-checks the program and follows every use of factoryLocalJobs back
// through the functions that use it: none of them is reached from main or
// any package-level initialisation, so the server runner, which runs from
// main, cannot reach the local token there. Wiring a window seam into a
// production path makes this test fail, and that path must then go through
// the job's doors when it serves the organization's server runner.
func TestTheServerRunnerCannotReachTheRemoteDoorsLocalToken(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the whole program")
	}
	out, err := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}", ".").Output()
	if err != nil {
		t.Fatalf("go list -export: %v", err)
	}
	exports := map[string]string{}
	scan := bufio.NewScanner(bytes.NewReader(out))
	for scan.Scan() {
		path, file, _ := strings.Cut(scan.Text(), "\t")
		exports[path] = file
	}
	fset := token.NewFileSet()
	// The program's own files for this platform, as go build reads them.
	listed, err := exec.Command("go", "list", "-f", "{{join .GoFiles \"\\n\"}}", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var files []*ast.File
	for _, name := range strings.Fields(string(listed)) {
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
	if _, err := conf.Check("main", fset, files, info); err != nil {
		t.Fatalf("type-check: %v", err)
	}

	// usedBy maps each function to the top-level declarations that use it;
	// a package-level var or init counts as "init", main as "main".
	usedBy := map[types.Object]map[string]bool{}
	declOf := map[string]types.Object{}
	for _, f := range files {
		for _, decl := range f.Decls {
			owner := "init"
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Name.Name != "init" {
				obj := info.Defs[fd.Name]
				owner = obj.(*types.Func).FullName()
				declOf[owner] = obj
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				if fn, ok := info.Uses[id].(*types.Func); ok && fn.Pkg() != nil && fn.Pkg().Path() == "main" {
					if usedBy[fn] == nil {
						usedBy[fn] = map[string]bool{}
					}
					usedBy[fn][owner] = true
				}
				return true
			})
		}
	}
	// No interface here declares compose, so it is reached only directly.
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if it, ok := n.(*ast.InterfaceType); ok {
				for _, m := range it.Methods.List {
					for _, name := range m.Names {
						if name.Name == "compose" {
							t.Fatalf("%s: an interface declares compose", fset.Position(name.Pos()))
						}
					}
				}
			}
			return true
		})
	}

	start := declOf["main.factoryLocalJobs"]
	if start == nil {
		t.Fatal("factoryLocalJobs is gone; check its replacement's path to a local token")
	}
	reach := map[string]bool{}
	queue := []types.Object{start}
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		for owner := range usedBy[fn] {
			if reach[owner] {
				continue
			}
			reach[owner] = true
			if obj := declOf[owner]; obj != nil {
				queue = append(queue, obj)
			}
		}
	}
	users := []string{}
	for owner := range reach {
		users = append(users, owner)
	}
	sort.Strings(users)
	if reach["main.main"] || reach["init"] {
		t.Fatalf("factoryLocalJobs is reached from the program through %v", users)
	}
	if len(users) == 0 || !reach["(*main.factoryConnection).compose"] {
		t.Fatalf("factoryLocalJobs' users = %v, want compose among them", users)
	}
	t.Logf("factoryLocalJobs is used only by %v", users)
}
