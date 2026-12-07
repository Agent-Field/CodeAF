package serve

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

// A learning call is shown the Library's existing page titles, so it can
// update a waiting suggestion or skip what a published page covers instead of
// writing the same page again; and an answer that repeats a published page's
// title is not kept as a second page.
func TestOrgLearningSeesExistingTitlesAndNeverRepeatsAPublishedPage(t *testing.T) {
	o := newWSOrg(t)
	if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "owner", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := o.st.EditOrgLibrary(func(all factory.OrgLibrary) error {
		all["lb_deploy"] = factory.OrgLibraryPage{ID: "lb_deploy", Title: "Deploy checklist", Body: "Canary first.", By: "maya", CreatedAt: o.now, UpdatedAt: o.now}
		all["lb_webhook"] = factory.OrgLibraryPage{ID: "lb_webhook", Title: "Webhook retries", Body: "72 hours.", By: factory.OrgLearnedBy, CreatedAt: o.now, UpdatedAt: o.now, Learned: true, Held: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var system, records string
	o.h.config.OrgLearnRun = func(_ context.Context, _, _, input string, price factory.AfiPrice) (string, float64, error) {
		system, records, _ = strings.Cut(input, "\n\n")
		return `{"pages":[{"title":"deploy checklist","body":"Canary first, again."},{"title":"Webhook retries","body":"96 hours."}]}`, price.RunUSD / 2, nil
	}
	quote := factory.OrgLearningQuote{ID: "q1", Model: "m", CallUSD: 0.01, Prompt: 0.1, Completion: 0.4}
	o.h.runOrgLearning(context.Background(), quote, factory.OrgLearningRun{QuoteID: "q1", CapUSD: 1}, []string{"## Integrations / Webhooks\nLeo: retries now last 96 hours.\n"})

	if strings.Contains(system, "Deploy checklist") || strings.Contains(system, "Webhook retries") {
		t.Fatalf("the titles are data and belong with the records, not in the instructions:\n%s", system)
	}
	for _, title := range []string{"Deploy checklist", "Webhook retries"} {
		if !strings.Contains(records, title) {
			t.Fatalf("the learning call was not shown the existing page %q:\n%s", title, records)
		}
	}
	lib, err := o.st.OrgLibrary()
	if err != nil {
		t.Fatal(err)
	}
	deploys := 0
	for _, p := range lib {
		if strings.EqualFold(p.Title, "Deploy checklist") {
			deploys++
		}
	}
	if deploys != 1 || lib["lb_deploy"].Body != "Canary first." {
		t.Fatalf("a published page was repeated or touched: %+v", lib)
	}
	if len(lib) != 2 || lib["lb_webhook"].Body != "96 hours." {
		t.Fatalf("the waiting suggestion was not updated in place: %+v", lib)
	}
}

// However large the Library, the instructions and the titles shown together
// stay within what a quote prices for instructions.
func TestOrgLearningTitlesStayWithinTheQuotedInstructions(t *testing.T) {
	lib := factory.OrgLibrary{}
	for i := 0; i < 2000; i++ {
		id := fmt.Sprintf("lb_%04d", i)
		lib[id] = factory.OrgLibraryPage{ID: id, Title: fmt.Sprintf("A fairly long page title about topic number %d", i), Body: strings.Repeat("Ünïcode words ", 40), Held: i%3 == 0}
	}
	chunk := "## Records\nSam: hello\n"
	input := orgLearnPrompt(lib, chunk)
	if !strings.HasSuffix(input, chunk) {
		t.Fatal("the records are not the end of the input")
	}
	if over := len(input) - len(chunk); over > factory.OrgLearnInstructionBytes {
		t.Fatalf("instructions and titles take %d bytes, more than the %d a quote prices", over, factory.OrgLearnInstructionBytes)
	}
}
