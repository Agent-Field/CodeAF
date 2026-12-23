package provider

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// A learner can be a plain map or hide behind a constructor. Account for every
// package variable so a new one needs review even if its name lacks "shared".
func TestEverySharedLearnerIsReset(t *testing.T) {
	fset, files := funnelPackage(t)
	globals := make(map[string]token.Pos)
	functions := make(map[string]*ast.BlockStmt)
	rig, err := parser.ParseFile(fset, "learners_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	files["learners_test.go"] = rig
	for _, file := range files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					functions[d.Name.Name] = d.Body
				}
			case *ast.GenDecl:
				if file != rig && d.Tok == token.VAR {
					for _, spec := range d.Specs {
						for _, name := range spec.(*ast.ValueSpec).Names {
							globals[name.Name] = name.Pos()
						}
					}
				}
			}
		}
	}

	// Sentinels, fixed tables and patterns never learn from a call.
	// Settings, hooks and clocks are installed explicitly by their owners.
	// Transports, locks and work in flight carry no routing verdict.
	for _, name := range strings.Fields(`
		_ ErrActualAttemptObserverInstalled ErrActualAttemptNilObserver ErrActualAttemptNoToken
		ErrNoAPIKey ErrRequestEvidenceChanged errNoSheetForModel ErrVideoTimeout ErrMediaTooLarge
		ErrQuotePrompt ErrQuoteOverrun ErrQuoteUnsupported ErrQuoteUnconfirmed errSSEMessageTooLarge
		affordableWords thinkTags runningApp ephemeralBreakpoint cacheControlDomains endingWords
		contextLimitPatterns inputLimitPattern outputLimitPattern anthropicLimitPattern
		endpointRefusalPhrases overflowPhrases relaxRungs receiptRetrySchedule forbiddenPhrases
		paymentPhrases pathFaultPhrases transcriptionFormats transcriptionExtensions
		streamUsageRefusal vouchedRewriteDomains

		paymentRequired dispatchNow factoryJobOpener lanePin laneGuard personAtTheDoor
		limiterSpokenWithin phaseReader installedRouting stallFirstBound stallGapBound
		stallBufferedBound stallWallFloor stallWallMeasured stallWallCeiling stallGapLumpTokens
		stallGapFloor stallCeiling stallPatience

		requestSessionSeq lanePinMu patientMu patientPool offers phaseMu uncarriedMu
		receiptHurry transportOnce shared streaming
	`) {
		delete(globals, name)
	}

	// Follow the rig's reset helpers. Reading a memo or locking it is insufficient.
	forget := func(expr ast.Expr) {
		if field, ok := expr.(*ast.SelectorExpr); ok {
			expr = field.X
		}
		if id, ok := expr.(*ast.Ident); ok {
			delete(globals, id.Name)
		}
	}
	var visit func(string)
	visit = func(name string) {
		body := functions[name]
		if body == nil {
			t.Fatalf("missing reset function %s", name)
		}
		for _, stmt := range body.List {
			switch s := stmt.(type) {
			case *ast.AssignStmt:
				if s.Tok == token.ASSIGN {
					for _, lhs := range s.Lhs {
						forget(lhs)
					}
				}
			case *ast.ExprStmt:
				call, ok := s.X.(*ast.CallExpr)
				if !ok {
					continue
				}
				switch fn := call.Fun.(type) {
				case *ast.Ident:
					if fn.Name == "clear" {
						forget(call.Args[0])
					} else if strings.HasPrefix(fn.Name, "forget") {
						visit(fn.Name)
					}
				case *ast.SelectorExpr:
					if fn.Sel.Name == "resetForTests" {
						forget(fn.X)
					}
				}
			}
		}
	}
	visit("resetSharedLearners")
	for name, pos := range globals {
		t.Errorf("%s: reset %s in resetSharedLearners or explain why it cannot learn", fset.Position(pos), name)
	}
}
