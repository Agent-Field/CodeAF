package phoneops

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestPhoneJournalRetriesAndAmbiguousDelivery(t *testing.T) {
	j := Journal{Root: t.TempDir()}
	raw := json.RawMessage(`{"answer":1}`)
	count := 0
	apply := func() (Result, error) { count++; return Result{State: "accepted"}, nil }
	for i := 0; i < 2; i++ {
		got, err := j.Apply("caller", "key", raw, apply)
		if err != nil || got.State != "accepted" || count != 1 {
			t.Fatalf("attempt %d: %+v %v count=%d", i, got, err, count)
		}
	}
	if got, err := j.Apply("caller", "key", json.RawMessage(`{}`), apply); err != nil || got.Reason != "key_conflict" || count != 1 {
		t.Fatalf("changed retry: %+v %v", got, err)
	}
	if _, err := j.Apply("caller", "lost", raw, func() (Result, error) { return Result{}, errors.New("process interrupted") }); err == nil {
		t.Fatal("expected interruption")
	}
	reopened := Journal{Root: j.Root}
	if got, err := reopened.Apply("caller", "lost", raw, apply); err != nil || got.State != "ambiguous" || count != 1 {
		t.Fatalf("ambiguous retry: %+v %v", got, err)
	}
}
