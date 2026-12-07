package store

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A FACTORY KEEPS EACH FINISHED ROUND OF A STEP'S CONVERSATION by job, step and
// round: a round sent again replaces itself, rounds read back oldest first,
// another job's are its own, and dropping a job deletes all of its.
func TestStepConversationsAreKeptPerJobStepAndRound(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.StepConversation(7, "build", 1); err != nil || found {
		t.Fatalf("nothing kept yet: found=%v err=%v", found, err)
	}
	first := factory.StepConversation{Step: "build", Round: 1, Entries: []factory.StepEntry{{Role: "user", Text: "fix the loader"}}}
	second := factory.StepConversation{Step: "build", Round: 2, Entries: []factory.StepEntry{{Role: "agent", Text: "Fixed."}}}
	for _, c := range []factory.StepConversation{second, first, first} {
		if err := st.PutStepConversation(7, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutStepConversation(8, factory.StepConversation{Step: "build/../x", Round: 1, Entries: []factory.StepEntry{{Role: "agent", Text: "other job"}}}); err != nil {
		t.Fatal(err)
	}
	got, found, err := st.StepConversation(7, "build", 2)
	if err != nil || !found || len(got.Entries) != 1 || got.Entries[0].Text != "Fixed." {
		t.Fatalf("round 2: %+v found=%v err=%v", got, found, err)
	}
	rounds, err := st.StepConversationRounds(7, "build")
	if err != nil || len(rounds) != 2 || rounds[0] != 1 || rounds[1] != 2 {
		t.Fatalf("rounds %v err=%v, want [1 2]", rounds, err)
	}
	if err := st.PutStepConversation(7, factory.StepConversation{Step: "", Round: 1}); err == nil {
		t.Fatal("a conversation naming no step was kept")
	}
	if err := st.DeleteStepConversations(7); err != nil {
		t.Fatal(err)
	}
	if rounds, err := st.StepConversationRounds(7, "build"); err != nil || len(rounds) != 0 {
		t.Fatalf("after the drop: %v err=%v", rounds, err)
	}
	if _, found, _ := st.StepConversation(8, "build/../x", 1); !found {
		t.Fatal("dropping job 7 deleted job 8's conversation")
	}
}
