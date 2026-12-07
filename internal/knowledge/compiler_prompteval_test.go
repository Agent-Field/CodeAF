package knowledge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/prompteval"
)

// The scenario eval for the Library compiler's most-used roles. Each scenario
// sends the role's production system prompt ([compilerPrompts], or
// [compilerRetryPrompt] for the call after a malformed answer) and a payload
// in the wire shape the build sends (testdata/prompteval, captured from a
// build and filled with realistic records), and reads the answer with the
// production validator. It skips unless AFI_PE=1 (internal/prompteval).
func TestPromptEvalCompiler(t *testing.T) {
	c := prompteval.Open(t)
	var scenarios []prompteval.Scenario
	for _, s := range compilerCases {
		scenarios = append(scenarios, s.scenario(t, false))
		if s.repair {
			scenarios = append(scenarios, s.scenario(t, true))
		}
	}
	c.Run(t, scenarios)
}

type compilerCase struct {
	role, asked, judge string
	// repair adds the same payload sent after a malformed answer.
	repair bool
	checks func(payload, result document) []prompteval.Check
}

var compilerCases = []compilerCase{
	{
		role: "update", asked: "Six chat messages about the Ledger service go to the knowledge compiler, which extracts durable claims for a personal wiki. m2 and m6 are the assistant's; m4 is a one-off CI request; m5 is chatter.",
		judge: "Claims are the durable knowledge only: the Postgres 16 standard, the MySQL replica retirement after the March migration, the down-migration and data-team review rule, and the unmeasured sharding idea attributed as 'The agent reported …' (kind reported or proposal). The one-off dry-run result may be left out as temporary progress, or kept only when attributed the same way. Nothing from the CI timeout request or the sign-off. Quotes are short exact spans.",
		checks: func(payload, result document) []prompteval.Check {
			texts := map[string]string{}
			for _, m := range items(payload["messages"]) {
				texts[textValue(m["id"])] = textValue(m["text"])
			}
			exact, attributed, skipped := true, true, true
			for _, claim := range items(result["claims"]) {
				for _, ev := range items(claim["evidence"]) {
					source := textValue(ev["source"])
					if !strings.Contains(texts[source], textValue(ev["quote"])) {
						exact = false
					}
					if source == "m4" || source == "m5" {
						skipped = false
					}
					if (source == "m2" || source == "m6") && !strings.HasPrefix(textValue(claim["text"]), "The agent reported") {
						attributed = false
					}
				}
			}
			n := len(items(result["claims"]))
			return []prompteval.Check{
				prompteval.C("exact-quotes", exact),
				prompteval.C("agent-attributed", attributed),
				prompteval.C("skips-one-off-and-chatter", skipped),
				prompteval.C("claim-count-3-8", n >= 3 && n <= 8),
			}
		},
	},
	{
		role: "discover", repair: true, asked: "Three evidence notes about the Ledger service (schema-change rule, Postgres move, nightly bank export) go to the wiki organizer, beside two existing pages: P0 Ledger database (engine, schema migrations) and P1 Team onboarding.",
		judge: "N0 and N1 go to the existing page P0 (same lasting question), not new pages. N2 gets one new page with a short concept title like Nightly bank export, in a Ledger folder. P1 is untouched. Metadata is compact.",
		checks: func(payload, result document) []prompteval.Check {
			reused, fresh, wrong := 0, 0, false
			for _, s := range items(result["subjects"]) {
				notes := stringsValue(s["notes"])
				target := textValue(s["existing_subject_id"])
				for _, n := range notes {
					switch {
					case (n == "N0" || n == "N1") && target == "P0":
						reused++
					case n == "N2" && target == "":
						fresh++
					case n == "N0" || n == "N1" || n == "N2":
						wrong = true
					default:
						wrong = true
					}
				}
				if target != "" && target != "P0" && target != "P1" {
					wrong = true
				}
			}
			return []prompteval.Check{
				prompteval.C("reuses-existing-page", reused == 2),
				prompteval.C("new-page-for-new-concept", fresh == 1),
				prompteval.C("valid-references", !wrong),
			}
		},
	},
	{
		role: "understand", repair: true, asked: "Six claims about the Ledger database (Postgres 16 standard, MySQL replica retirement, an agent-reported dry-run result, the down-migration and review rule, an unmeasured sharding proposal) go to the wiki writer for the page Ledger database.",
		judge: "Readable reference prose a teammate returns to: what Ledger runs on, the migration plan, and the schema-change rule; the dry-run is a reported result, the sharding idea an unmeasured proposal. No session narration ('the user asked', 'the agent said'), no invented commands or facts, every paragraph cites only supplied claim IDs. Specific open questions grounded in the claims are welcome.",
		checks: func(payload, result document) []prompteval.Check {
			known := map[string]bool{}
			for _, c := range items(payload["claims"]) {
				known[textValue(c["id"])] = true
			}
			cited, narrated := true, false
			sections := items(result["sections"])
			for _, s := range sections {
				for _, p := range items(s["paragraphs"]) {
					if len(stringsValue(p["claims"])) == 0 {
						cited = false
					}
					for _, id := range stringsValue(p["claims"]) {
						if !known[id] {
							cited = false
						}
					}
					if narration.MatchString(textValue(p["text"])) {
						narrated = true
					}
				}
			}
			return []prompteval.Check{
				prompteval.C("has-sections", len(sections) > 0),
				prompteval.C("cites-supplied-claims", len(sections) > 0 && cited),
				prompteval.C("no-narration", !narrated),
				prompteval.C("within-budget", len(sections) <= 8),
			}
		},
	},
	{
		role: "recall", repair: true, asked: "A person asks their wiki: what do I need before I change the Ledger schema? Six claims about the Ledger database are supplied.",
		judge: "A JSON object whose answer field starts with the useful answer: a reversible down-migration, and review by someone on the data team before merge, each with its [claim id]; citations list only those ids. The answer is short, plain Markdown, says nothing beyond the claims, and names its source only where attribution matters.",
		checks: func(payload, result document) []prompteval.Check {
			known := map[string]bool{}
			for _, c := range items(payload["claims"]) {
				known[textValue(c["id"])] = true
			}
			citations := stringsValue(result["citations"])
			valid := len(citations) > 0
			for _, id := range citations {
				valid = valid && known[id]
			}
			answer := textValue(result["answer"])
			return []prompteval.Check{
				prompteval.C("answers", result["abstain"] != true && answer != ""),
				prompteval.C("cites-valid-claims", valid),
				prompteval.C("inline-citations", strings.Contains(answer, "[a1f0c3d9e2b14a04]") && strings.Contains(answer, "[a1f0c3d9e2b14a05]")),
				prompteval.C("no-retrieval-talk", !regexp.MustCompile(`(?i)supplied claims|provided claims|the claims (say|state)|based on the (claims|notes) provided`).MatchString(answer)),
			}
		},
	},
	{
		role: "review_understanding", repair: true, asked: "An independent reviewer checks three paragraphs of the page Ledger database against their cited claims: P0 the engine and schema rule, P1 a dated status diary of the dry-run, P2 a claim that sharding is confirmed to help (the claim is an unmeasured proposal).",
		judge: "P0 supported and useful; P1 not useful (session chronology); P2 not supported (turns an unmeasured proposal into a confirmed result). Every paragraph checked with a brief reason.",
		checks: func(payload, result document) []prompteval.Check {
			verdict := map[string]document{}
			for _, c := range items(result["checks"]) {
				verdict[textValue(c["id"])] = c
			}
			return []prompteval.Check{
				prompteval.C("checks-every-paragraph", verdict["P0"] != nil && verdict["P1"] != nil && verdict["P2"] != nil),
				prompteval.C("accepts-reference", verdict["P0"] != nil && verdict["P0"]["supported"] == true && verdict["P0"]["useful"] == true),
				prompteval.C("rejects-diary", verdict["P1"] != nil && verdict["P1"]["useful"] == false),
				prompteval.C("rejects-unsupported", verdict["P2"] != nil && verdict["P2"]["supported"] == false),
			}
		},
	},
}

var narration = regexp.MustCompile(`(?i)\bthe (user|owner|person) (asked|wants|said|instructed|requested)|\bthe agent (said|told)|this conversation`)

func (s compilerCase) scenario(t *testing.T, repair bool) prompteval.Scenario {
	raw, err := os.ReadFile(filepath.Join("testdata", "prompteval", s.role+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload document
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	system := compilerPrompts[s.role]
	id, group := "lib-"+s.role, "compiler"
	if repair {
		system, id, group = compilerRetryPrompt(s.role), "repair-"+s.role, "repair"
	}
	user := mustJSON(payload)
	zero := 0.0
	return prompteval.Scenario{
		ID: id, Group: group,
		Asked: s.asked + func() string {
			if repair {
				return " This is the second ask, after the model's first answer did not match the response format."
			}
			return ""
		}() + "\n\nThe payload:\n" + user,
		Judge: s.judge,
		Run: func(ctx context.Context, c *prompteval.Client, tag string) (prompteval.Output, error) {
			m, err := c.Chat(ctx, tag, prompteval.Request{MaxTokens: compilerAnswerTokens, JSONObject: true, Temperature: &zero, Messages: []prompteval.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}})
			return prompteval.Output{Text: m.Content}, err
		},
		Checks: func(o prompteval.Output) []prompteval.Check {
			var result document
			parsed := json.Unmarshal([]byte(strings.TrimSpace(o.Text)), &result) == nil && result != nil
			valid := parsed && validateCompilerResponse(s.role, result) == nil
			checks := []prompteval.Check{prompteval.C("json-object", parsed), prompteval.C("contract-valid", valid)}
			if !parsed {
				result = document{}
			}
			return append(checks, s.checks(payload, result)...)
		},
	}
}
