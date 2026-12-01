package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// Everything else in this database is searchable. The conversation was not, so
// anything the person only ever SAID — never spliced into a job — was
// unreachable by every read in the product, and the head answered "remember that
// pricing analysis from January?" out of a twenty-message window that did not
// contain January.
func TestConversationIsFoundByItsWordsMonthsLater(t *testing.T) {
	graph := openTestStore(t, filepath.Join(t.TempDir(), "graph.db"))

	old, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser,
		Body: "the pricing analysis said the enterprise ladder beats per-seat above forty users"})
	if err != nil {
		t.Fatal(err)
	}
	for index := range 40 {
		if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleAgent,
			Body: "ordinary chatter number " + string(rune('a'+index%26))}); err != nil {
			t.Fatal(err)
		}
	}

	// Not the original sentence: the words a person reaches for months later.
	hits, err := graph.SearchMessages("what did we decide about enterprise pricing", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("the conversation index found nothing")
	}
	if hits[0].Seq != old.Seq {
		t.Fatalf("top hit was #%d (%q), want the pricing line #%d", hits[0].Seq, hits[0].Body, old.Seq)
	}
	if hits[0].Role != RoleUser || hits[0].SessionID != "s1" || hits[0].Age == "" {
		t.Fatalf("a hit could not say who said it or when: %+v", hits[0])
	}

	// Scoped to a thread that never held it, the honest answer is nothing.
	scoped, err := graph.SearchMessages("enterprise pricing", "s2", 5)
	if err != nil || len(scoped) != 0 {
		t.Fatalf("session-scoped search leaked another thread: %+v err=%v", scoped, err)
	}
}

// The index is a materialized view of the journal like every other one here, so
// a rebuild must reproduce it exactly rather than quietly losing the past.
func TestConversationIndexSurvivesRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "graph.db")
	graph := openTestStore(t, path)
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser,
		Body: "let's call the migration cutover the beacon window"}); err != nil {
		t.Fatal(err)
	}
	before, err := graph.SearchMessages("beacon window cutover", "", 5)
	if err != nil || len(before) != 1 {
		t.Fatalf("before rebuild = %+v err=%v", before, err)
	}
	if err := graph.Rebuild(); err != nil {
		t.Fatal(err)
	}
	after, err := graph.SearchMessages("beacon window cutover", "", 5)
	if err != nil || len(after) != 1 || after[0].Seq != before[0].Seq {
		t.Fatalf("after rebuild = %+v err=%v, want the same single hit", after, err)
	}
}

// A database written before the index existed is exactly the one worth
// searching. An index that only covered what was said after the upgrade would
// be honest about nothing.
func TestTheConversationIndexBackfillsAnOlderDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	graph := openTestStore(t, path)
	said, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser,
		Body: "we settled on the seat ladder for the january pricing analysis"})
	if err != nil {
		t.Fatal(err)
	}
	// Rewind the database to before this index existed.
	if _, err := graph.db.Exec(`DROP TABLE messages_fts`); err != nil {
		t.Fatal(err)
	}
	if err := graph.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	hits, err := reopened.SearchMessages("january pricing analysis", "", 5)
	if err != nil || len(hits) != 1 || hits[0].Seq != said.Seq {
		t.Fatalf("backfilled search = %+v err=%v", hits, err)
	}
	if !strings.Contains(hits[0].Body, "seat ladder") {
		t.Fatalf("backfilled hit lost its body: %+v", hits[0])
	}
}

// A search PLACE ranks across every conversation, so a row has to be able to say
// WHICH conversation it came out of — the one fact a bare message hit does not
// carry, and the reason this variant exists at all.
func TestASearchAcrossConversationsNamesTheThreadEachHitCameFrom(t *testing.T) {
	graph := openTestStore(t, filepath.Join(t.TempDir(), "across.db"))
	if _, err := graph.OpenSession("s1", "the pricing ladder", "chat"); err != nil {
		t.Fatal(err)
	}
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser,
		Body: "the enterprise ladder beats per-seat above forty users"}); err != nil {
		t.Fatal(err)
	}
	// A thread nobody ever opened a row for: unknown name, and never a made-up one.
	if _, err := graph.PostMessage(Message{SessionID: "s2", Role: RoleUser,
		Body: "the per-seat ladder is what the enterprise customers asked about"}); err != nil {
		t.Fatal(err)
	}

	hits, err := graph.SearchConversations("enterprise ladder", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("found %d hits across two threads: %+v", len(hits), hits)
	}
	named := map[string]string{}
	for _, hit := range hits {
		if hit.SessionID == "" || hit.Body == "" || hit.Time.IsZero() || hit.Age == "" {
			t.Fatalf("a hit could not say where, what or when: %+v", hit)
		}
		named[hit.SessionID] = hit.Title
	}
	if named["s1"] != "the pricing ladder" {
		t.Fatalf("the named thread came back as %q", named["s1"])
	}
	if named["s2"] != "" {
		t.Fatalf("an unnamed thread was given the name %q", named["s2"])
	}
}

// A query nothing can be made of is a miss and not an error, exactly as it is
// for the read this one is a variant of.
func TestASearchAcrossConversationsAnswersNothingToNothing(t *testing.T) {
	graph := openTestStore(t, filepath.Join(t.TempDir(), "nothing.db"))
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser, Body: "something real"}); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"", "   ", "!!!", `" OR 1=1 --`} {
		hits, err := graph.SearchConversations(query, 5)
		if err != nil {
			t.Fatalf("query %q was an error rather than a miss: %v", query, err)
		}
		if len(hits) != 0 {
			t.Fatalf("query %q found %d hits", query, len(hits))
		}
	}
}

// One body is a pointer back into a conversation and never a replay of it.
func TestASearchAcrossConversationsBoundsWhatItQuotes(t *testing.T) {
	graph := openTestStore(t, filepath.Join(t.TempDir(), "bounded.db"))
	long := "beacon " + strings.Repeat("and then a great deal more was said about it ", 60)
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser, Body: long}); err != nil {
		t.Fatal(err)
	}
	hits, err := graph.SearchConversations("beacon", 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("found %d hits, %v", len(hits), err)
	}
	if len(hits[0].Body) > messageSearchBytes+8 {
		t.Fatalf("a hit quoted %d bytes, past the bound of %d", len(hits[0].Body), messageSearchBytes)
	}
}

func TestConversationSearchReturnsOnlyWordsPeopleRead(t *testing.T) {
	graph := openTestStore(t, filepath.Join(t.TempDir(), "prose.db"))
	user := "Please draft the launch email."
	reply := "The launch email is ready for review."
	for _, msg := range []Message{
		{Role: RoleUser, Body: user},
		{Role: RoleAgent, Body: reply},
		{Role: RoleAgent, Body: `[tool call: work_workstream_get({"title":"Launch email"})]`},
		{Role: RoleAgent, Body: "[full text · 20000 bytes · output.txt]\n\n[tool call: work_search({\"query\":\"launch email\"})]"},
		{Role: RoleSystem, Body: `{"task":{"done_by":"Afi","title":"Launch email"}}`},
		{Role: RoleAgent, Body: "[full text · 20000 bytes · output.txt]\n\nThe glossary defines the marker below.\n\n[tool call: example()]"},
	} {
		msg.SessionID = "s1"
		if _, err := graph.PostMessage(msg); err != nil {
			t.Fatal(err)
		}
	}
	for _, limit := range []int{2, 10} {
		hits, err := graph.SearchConversations("launch email", limit)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]Role{}
		for _, hit := range hits {
			got[hit.Body] = hit.Role
		}
		if len(hits) != 2 || got[user] != RoleUser || got[reply] != RoleAgent {
			t.Fatalf("limit %d: want the user's and assistant's prose, got %#v", limit, got)
		}
	}
	if hits, err := graph.SearchConversations("glossary", 2); err != nil || len(hits) != 1 || !strings.Contains(hits[0].Body, "The glossary defines the marker below.") {
		t.Fatalf("want the assistant's spilled prose, got %+v, err=%v", hits, err)
	}
}

func TestConversationSearchNeverIndexesEmbeddedActionPayloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "action.db")
	graph := openTestStore(t, path)
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleAgent,
		Body: `The launch email is ready. {"do":"open","place":"private-inbox"}`}); err != nil {
		t.Fatal(err)
	}
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleAgent,
		Body: `[{"workstreams":[{"title":"different-private"}]}]`}); err != nil {
		t.Fatal(err)
	}
	check := func(graph *Store) {
		t.Helper()
		for _, query := range []string{"private", "workstreams"} {
			if hits, err := graph.SearchConversations(query, 10); err != nil || len(hits) != 0 {
				t.Fatalf("private payload matched %q, hits=%+v err=%v", query, hits, err)
			}
		}
		hits, err := graph.SearchConversations("launch email", 10)
		if err != nil || len(hits) != 1 || hits[0].Body != "The launch email is ready." {
			t.Fatalf("want only the launch email prose, got %+v err=%v", hits, err)
		}
	}
	check(graph)
	if _, err := graph.db.Exec(`DROP TABLE conversation_fts`); err != nil {
		t.Fatal(err)
	}
	if err := graph.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openTestStore(t, path)
	check(reopened)
	if err := reopened.Rebuild(); err != nil {
		t.Fatal(err)
	}
	check(reopened)
}

func TestConversationSearchReturnsTheFTSTokenRanges(t *testing.T) {
	graph := openTestStore(t, filepath.Join(t.TempDir(), "highlights.db"))
	if _, err := graph.PostMessage(Message{SessionID: "s1", Role: RoleUser,
		Body: "🙂\n## Notes\nCafé and launch"}); err != nil {
		t.Fatal(err)
	}
	hits, err := graph.SearchConversations("cafe launch", 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("found %d hits, %v", len(hits), err)
	}
	matches := hits[0].ExcerptMatches
	if len(matches) != 2 || matches[0].Start != 12 || matches[0].End != 16 ||
		matches[1].Start != 21 || matches[1].End != 27 ||
		matches[0].SectionStart == nil || *matches[0].SectionStart != 3 {
		t.Fatalf("exact FTS matches = %+v", matches)
	}
}
