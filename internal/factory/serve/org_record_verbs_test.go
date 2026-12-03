package serve

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// EVERY ORGANIZATION VERB THE SERVER WRITES IS ON THE RECORD'S LIST. The
// record refuses a verb its table lacks, and the writers here keep going
// after a refused write, so a verb missing from record.OrgVerbs is a change
// that never reaches the record. This reads this package's source for every
// organization write whose verb is a literal, or a variable set from literals
// in the same function, and checks each against the table.
func TestEveryOrganizationVerbTheServerWritesIsOnTheRecordsList(t *testing.T) {
	kinds := map[string]string{
		"TeamChanged": record.TeamChanged, "WorkstreamChanged": record.WorkstreamChanged,
		"PolicyChanged": record.PolicyChanged, "RulesChanged": record.RulesChanged,
		"RoutesChanged": record.RoutesChanged, "SpendingChanged": record.SpendingChanged,
		"SettingsChanged": record.SettingsChanged, "OrgPolicyChanged": record.OrgPolicyChanged,
		"ResourceAccessChanged": record.ResourceAccessChanged, "AgentChanged": record.AgentChanged,
		"LibraryChanged": record.LibraryChanged, "PipelinesChanged": record.PipelinesChanged,
	}
	// writer: the argument index of the kind (-1 when fixed) and of the verb.
	type writer struct {
		kindArg, verbArg int
		kind             string
	}
	writers := map[string]writer{
		"recordOrg":        {kindArg: 1, verbArg: 2},
		"appendOrg":        {kindArg: 1, verbArg: 2},
		"recordAs":         {kindArg: 2, verbArg: 3},
		"recordWorkstream": {kindArg: -1, verbArg: 2, kind: record.WorkstreamChanged},
		"recordTeam":       {kindArg: -1, verbArg: 2, kind: record.TeamChanged},
		"recordTeamByLead": {kindArg: -1, verbArg: 2, kind: record.TeamChanged},
	}
	kindOf := func(e ast.Expr) string {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "record" {
				return kinds[sel.Sel.Name]
			}
		}
		return ""
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			// literals assigned to each local name in this function
			assigned := map[string][]string{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok || len(as.Lhs) != len(as.Rhs) {
					return true
				}
				for i, l := range as.Lhs {
					id, ok := l.(*ast.Ident)
					lit, isLit := as.Rhs[i].(*ast.BasicLit)
					if ok && isLit && lit.Kind == token.STRING {
						s, _ := strconv.Unquote(lit.Value)
						assigned[id.Name] = append(assigned[id.Name], s)
					}
				}
				return true
			})
			verbsOf := func(e ast.Expr) ([]string, bool) {
				switch v := e.(type) {
				case *ast.BasicLit:
					s, _ := strconv.Unquote(v.Value)
					return []string{s}, true
				case *ast.Ident:
					got, ok := assigned[v.Name]
					return got, ok
				}
				return nil, false
			}
			check := func(at token.Pos, kind string, verbs []string) {
				for _, verb := range verbs {
					if verb == "" {
						continue // an unset verb the writer guards
					}
					checked++
					if !slices.Contains(record.OrgVerbs[kind], verb) {
						t.Errorf("%s: %s writes %q, which record.OrgVerbs lacks", fset.Position(at), kind, verb)
					}
				}
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					sel, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					w, ok := writers[sel.Sel.Name]
					if !ok || len(n.Args) <= w.verbArg {
						return true
					}
					kind := w.kind
					if w.kindArg >= 0 {
						kind = kindOf(n.Args[w.kindArg])
					}
					if kind == "" {
						return true
					}
					if verbs, ok := verbsOf(n.Args[w.verbArg]); ok {
						check(n.Pos(), kind, verbs)
					} else if _, dynamic := n.Args[w.verbArg].(*ast.BinaryExpr); dynamic && !strings.HasPrefix(fset.Position(n.Pos()).Filename, "workstream_parts.go") {
						t.Errorf("%s: an organization verb built at run time cannot be checked; put what varies in the detail", fset.Position(n.Pos()))
					}
				case *ast.CompositeLit:
					sel, ok := n.Type.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Event" {
						return true
					}
					var kind string
					var verb ast.Expr
					for _, el := range n.Elts {
						kv, ok := el.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						switch key, _ := kv.Key.(*ast.Ident); {
						case key == nil:
						case key.Name == "Kind":
							kind = kindOf(kv.Value)
						case key.Name == "Verb":
							verb = kv.Value
						}
					}
					if kind != "" && verb != nil {
						if verbs, ok := verbsOf(verb); ok {
							check(n.Pos(), kind, verbs)
						}
					}
				}
				return true
			})
		}
	}
	if checked < 50 {
		t.Fatalf("checked only %d organization writes; the scan is not finding the writers", checked)
	}
}

// THE PARTS' VERBS ARE BUILT FROM THEIR KINDS ("added wake"), so each kind's
// words are checked here instead.
func TestEveryWorkstreamPartVerbIsOnTheRecordsList(t *testing.T) {
	for _, k := range []partKind{wakesPart, suggestionsPart} {
		for _, verb := range []string{"added " + k.one, "changed " + k.one} {
			if !slices.Contains(record.OrgVerbs[record.WorkstreamChanged], verb) {
				t.Errorf("record.OrgVerbs lacks %q", verb)
			}
		}
	}
}
