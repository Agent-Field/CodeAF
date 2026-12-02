package knowledge

import (
	"context"
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
)

// A BUILD THE PERSON CAPPED STOPS BEFORE THE CALL THAT WOULD PASS THE CAP.
// Spend from before the build does not count against it, and a build with no
// cap is not stopped.
func TestACappedBuildRefusesTheNextModelCallAtItsCap(t *testing.T) {
	v := Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	db, err := v.database()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("INSERT INTO receipts(id,model,role,cost,payload) VALUES('before','m','learn',5,'{}')"); err != nil {
		t.Fatal(err)
	}
	if err = v.StartBuildCapped(0.5); err != nil {
		t.Fatal(err)
	}
	m := compilerModel{ctx: context.Background(), root: v.root, db: db}
	if _, err = m.callContext(context.Background()); err != nil {
		t.Fatalf("under the cap: %v", err)
	}
	if _, err = db.Exec("INSERT INTO receipts(id,model,role,cost,payload) VALUES('during','m','learn',0.5,'{}')"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.callContext(context.Background()); !errors.Is(err, ErrBuildCap) {
		t.Fatalf("at the cap: %v", err)
	}
	if err = v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	if _, err = m.callContext(context.Background()); err != nil {
		t.Fatalf("an uncapped build: %v", err)
	}
}

func TestBuildEstimateGrowsWithInput(t *testing.T) {
	rates := catalog.TextRates{Input: 1e-6, Output: 4e-6}
	small, large := BuildEstimate(10_000, rates), BuildEstimate(1_000_000, rates)
	if small <= 0 || large <= small {
		t.Fatalf("estimates %v %v", small, large)
	}
}
